package term

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// openPTY opens a pseudo-terminal pair so EchoOff can be tested against a
// real terminal device. It skips the test if the system has no ptys.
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
	return m, s
}

func TestEchoOffOnPTY(t *testing.T) {
	_, s := openPTY(t)
	if !IsTerminal(s) {
		t.Fatal("pty slave not reported as terminal")
	}
	before, err := getTermios(s.Fd())
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag&syscall.ECHO == 0 {
		t.Fatal("pty starts with echo off; test assumes it is on")
	}

	restore, err := EchoOff(s)
	if err != nil {
		t.Fatalf("EchoOff: %v", err)
	}
	during, _ := getTermios(s.Fd())
	if during.Lflag&syscall.ECHO != 0 {
		t.Error("echo still on after EchoOff")
	}
	if during.Lflag&syscall.ICANON == 0 {
		t.Error("line editing turned off; want it kept")
	}
	if during.Lflag&syscall.ECHONL == 0 {
		t.Error("newline echo off; want Enter to still move the cursor")
	}

	restore()
	restore() // second call must be harmless
	after, _ := getTermios(s.Fd())
	if after.Lflag != before.Lflag {
		t.Errorf("Lflag after restore = %#x; want %#x", after.Lflag, before.Lflag)
	}
}

func TestHiddenInputIsNotEchoed(t *testing.T) {
	m, s := openPTY(t)
	restore, err := EchoOff(s)
	if err != nil {
		t.Fatal(err)
	}
	defer restore()

	const secret = "sk-ant-secret-value"
	if _, err := m.Write([]byte(secret + "\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, err := s.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != secret+"\n" {
		t.Fatalf("slave read %q", got)
	}
	// Only the newline should come back to the screen side.
	got := make(chan string, 1)
	go func() {
		n, _ := m.Read(buf)
		got <- string(buf[:n])
	}()
	select {
	case screen := <-got:
		if screen != "\r\n" && screen != "\n" {
			t.Errorf("screen shows %q; want only a newline", screen)
		}
	case <-time.After(5 * time.Second):
		t.Error("nothing echoed; want the newline")
	}
}

func TestMakeRawOnPTY(t *testing.T) {
	m, s := openPTY(t)
	before, err := getTermios(s.Fd())
	if err != nil {
		t.Fatal(err)
	}
	restore, err := MakeRaw(s)
	if err != nil {
		t.Fatalf("MakeRaw: %v", err)
	}
	during, _ := getTermios(s.Fd())
	for name, bit := range map[string]uint32{"ECHO": syscall.ECHO, "ICANON": syscall.ICANON, "ISIG": syscall.ISIG} {
		if during.Lflag&bit != 0 {
			t.Errorf("%s still on in raw mode", name)
		}
	}
	if during.Oflag&syscall.OPOST == 0 {
		t.Error("output processing turned off; want \\n to keep working")
	}
	// A Ctrl-C typed on the terminal must reach the program as a byte.
	if _, err := m.Write([]byte{3}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1)
	s.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := s.Read(buf); err != nil || n != 1 || buf[0] != 3 {
		t.Errorf("read %d %v %v; want the Ctrl-C byte", n, buf, err)
	}
	restore()
	restore()
	after, _ := getTermios(s.Fd())
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag {
		t.Errorf("settings not restored: Lflag %#x→%#x Iflag %#x→%#x", before.Lflag, after.Lflag, before.Iflag, after.Iflag)
	}
}

func TestWidthOnPTY(t *testing.T) {
	_, s := openPTY(t)
	ws := winsize{Row: 24, Col: 97}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, s.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws))); e != 0 {
		t.Skipf("TIOCSWINSZ: %v", e)
	}
	if got := Width(s); got != 97 {
		t.Errorf("Width = %d, want 97", got)
	}
	if got := Width(nil); got != 0 {
		t.Errorf("Width(nil) = %d", got)
	}
}

func TestEnableANSIOnPTY(t *testing.T) {
	_, s := openPTY(t)
	restore, err := EnableANSI(s)
	if err != nil {
		t.Fatalf("EnableANSI on a pty: %v", err)
	}
	restore()
	if CanShow(s) != nil {
		t.Error("CanShow on a Unix terminal should be nil (everything drawable)")
	}
}

func TestClearOnPTY(t *testing.T) {
	m, s := openPTY(t)
	if err := Clear(s); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	m.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := m.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != ansiClear {
		t.Errorf("Clear wrote %q, want %q", got, ansiClear)
	}
}
