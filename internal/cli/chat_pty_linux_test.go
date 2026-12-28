package cli

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// openPTY opens a pseudo-terminal pair, or skips the test without one.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pty support: %v", err)
	}
	var unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		m.Close()
		t.Skipf("unlockpt: %v", e)
	}
	var n uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		m.Close()
		t.Skipf("ptsname: %v", e)
	}
	s, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		t.Skipf("open pts: %v", err)
	}
	t.Cleanup(func() { s.Close(); m.Close() })
	// Drain what the program echoes to the terminal so writes never block.
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := m.Read(buf); err != nil {
				return
			}
		}
	}()
	return m, s
}

func lflag(t *testing.T, f *os.File) uint32 {
	t.Helper()
	var tio syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); e != 0 {
		t.Fatalf("TCGETS: %v", e)
	}
	return tio.Lflag
}

// waitUntil polls cond for up to 5 seconds.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestChatOnRealTerminal runs a chat on a pseudo-terminal: the editor must
// switch the terminal to raw mode for typing, back to normal for the reply,
// and leave it as it found it.
func TestChatOnRealTerminal(t *testing.T) {
	m, slave := openPTY(t)
	before := lflag(t, slave)
	if before&syscall.ICANON == 0 {
		t.Skip("pty doesn't start in canonical mode")
	}
	s := newAskEnv(t)
	var out, errb strings.Builder
	done := make(chan int, 1)
	go func() {
		done <- RunEnv(Env{
			Stdin: slave, Stdout: &out, Stderr: &errb,
			Getenv:    func(k string) string { return s.env[k] },
			NewClient: s.api.client,
			Now:       func() time.Time { return testNow },
		})
	}()
	raw := func() bool { return lflag(t, slave)&syscall.ICANON == 0 }
	waitUntil(t, "raw mode at the first prompt", raw)
	m.Write([]byte("Hi\x1b[D\x1b[D\x1b[Csay h\x1b[Ci\r")) // typed with arrow-key edits
	waitUntil(t, "the reply", func() bool { return s.api.messageCount() == 1 })
	waitUntil(t, "raw mode at the second prompt", raw)
	m.Write([]byte{4}) // Ctrl-D: leave
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit %d, stderr %q", code, errb.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("chat didn't end after Ctrl-D")
	}
	if after := lflag(t, slave); after != before {
		t.Errorf("terminal left changed: Lflag %#x, was %#x", after, before)
	}
	// "Hi", Left, Left, Right → cursor after "H"; type "say h" → "Hsay hi";
	// Right → end; "i" → "Hsay hii".
	equalTurns(t, turns(t, s, 0), "user: Hsay hii")
	if !strings.Contains(out.String(), okReply[:20]) || !strings.HasSuffix(out.String(), "Bye!\n") {
		t.Errorf("output: %q", out.String())
	}
}

// TestChatRealCtrlCStopsReply sends a real SIGINT (what Ctrl-C sends) while
// a reply is streaming on a pseudo-terminal: the reply must stop, the
// program must keep running, and the next prompt must work.
func TestChatRealCtrlCStopsReply(t *testing.T) {
	m, slave := openPTY(t)
	if lflag(t, slave)&syscall.ICANON == 0 {
		t.Skip("pty doesn't start in canonical mode")
	}
	s := newAskEnv(t)
	s.api.blockMessages = 1
	s.api.blocked = make(chan struct{}, 1)
	var out, errb lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- RunEnv(Env{
			Stdin: slave, Stdout: &out, Stderr: &errb,
			Getenv:    func(k string) string { return s.env[k] },
			NewClient: s.api.client,
			Now:       func() time.Time { return testNow },
		})
	}()
	raw := func() bool { return lflag(t, slave)&syscall.ICANON == 0 }
	waitUntil(t, "raw mode at the first prompt", raw)
	m.Write([]byte("Long story please\r"))
	select {
	case <-s.api.blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("reply never started")
	}
	waitUntil(t, "the first words of the reply", func() bool { return strings.HasSuffix(out.String(), replyLabel+"Hello") })
	// The reply is streaming, so Featherlight is listening for Ctrl-C.
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the stop note", func() bool { return strings.Contains(errb.String(), "Stopped.") })
	waitUntil(t, "raw mode at the next prompt", raw)
	m.Write([]byte("Thanks\r"))
	waitUntil(t, "the second reply", func() bool { return s.api.messageCount() == 2 })
	waitUntil(t, "raw mode after the second reply", raw)
	m.Write([]byte{4})
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit %d, stderr %q", code, errb.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("chat didn't end after Ctrl-D")
	}
	equalTurns(t, turns(t, s, 1), "user: Long story please", "assistant: Hello", "user: Thanks")
}

// TestChatPasteOnRealTerminal pastes several lines the way a terminal with
// bracketed paste does: one message, and the mode is off again at the end.
func TestChatPasteOnRealTerminal(t *testing.T) {
	m, slave := openPTY(t)
	if lflag(t, slave)&syscall.ICANON == 0 {
		t.Skip("pty doesn't start in canonical mode")
	}
	s := newAskEnv(t)
	var out, errb lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- RunEnv(Env{
			Stdin: slave, Stdout: &out, Stderr: &errb,
			Getenv:    func(k string) string { return s.env[k] },
			NewClient: s.api.client,
			Now:       func() time.Time { return testNow },
		})
	}()
	raw := func() bool { return lflag(t, slave)&syscall.ICANON == 0 }
	waitUntil(t, "raw mode at the first prompt", raw)
	waitUntil(t, "bracketed paste on", func() bool { return strings.Contains(out.String(), "\x1b[?2004h") })
	m.Write([]byte("\x1b[200~one\r\ttwo\r\x1b[201~"))
	waitUntil(t, "the pasted text", func() bool { return strings.Contains(out.String(), "one\u00b6 two\u00b6") })
	if s.api.messageCount() != 0 {
		t.Error("sent before Enter")
	}
	m.Write([]byte("\r"))
	waitUntil(t, "the reply", func() bool { return s.api.messageCount() == 1 })
	waitUntil(t, "raw mode at the second prompt", raw)
	m.Write([]byte{4})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("chat didn't end after Ctrl-D")
	}
	equalTurns(t, turns(t, s, 0), "user: one\n\ttwo")
	o := out.String()
	if strings.LastIndex(o, "\x1b[?2004l") < strings.LastIndex(o, "\x1b[?2004h") {
		t.Error("bracketed paste left on")
	}
}
