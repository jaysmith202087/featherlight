package cli

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeInterrupts stands in for os/signal: press sends a Ctrl-C to whoever
// is listening at that moment.
type fakeInterrupts struct {
	mu        sync.Mutex
	c         chan<- os.Signal
	listening int // how many times someone started listening
}

func (f *fakeInterrupts) notify(c chan<- os.Signal) func() {
	f.mu.Lock()
	f.c = c
	f.listening++
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.c = nil
		f.mu.Unlock()
	}
}

func (f *fakeInterrupts) press(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	c := f.c
	f.mu.Unlock()
	if c == nil {
		t.Error("Ctrl-C pressed while nothing was listening: it would have ended the program")
		return
	}
	c <- os.Interrupt
}

// lockedBuffer is a strings.Builder that can be read while being written.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// chatWithCtrlC runs a chat and presses Ctrl-C each time the fake API
// starts hanging, once stdout ends with pressAfter (so the text sent before
// the hang has been printed). It fails the test if the chat doesn't end in
// time.
func (s *setupEnv) chatWithCtrlC(t *testing.T, editor bool, stdin, pressAfter string, env func(*Env)) (int, string, string) {
	t.Helper()
	s.api.blocked = make(chan struct{}, 4)
	sig := &fakeInterrupts{}
	stop := make(chan struct{})
	defer close(stop)
	var out, errb lockedBuffer
	go func() {
		for {
			select {
			case <-s.api.blocked:
				deadline := time.Now().Add(5 * time.Second)
				for !strings.HasSuffix(out.String(), pressAfter) && time.Now().Before(deadline) {
					time.Sleep(2 * time.Millisecond)
				}
				sig.press(t)
			case <-stop:
				return
			}
		}
	}()
	e := Env{
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:          func(k string) string { return s.env[k] },
		NewClient:       s.api.client,
		Now:             func() time.Time { return testNow },
		forceEditor:     editor,
		notifyInterrupt: sig.notify,
	}
	if env != nil {
		env(&e)
	}
	done := make(chan int, 1)
	go func() { done <- RunEnv(e) }()
	select {
	case code := <-done:
		return code, out.String(), errb.String()
	case <-time.After(10 * time.Second):
		t.Fatal("chat didn't go on after Ctrl-C")
		return 0, "", ""
	}
}

func TestChatCtrlCStopsReplyAndKeepsChatting(t *testing.T) {
	s := newAskEnv(t)
	s.api.blockMessages = 1
	code, out, errOut := s.chatWithCtrlC(t, false, "Tell me a long story\nThanks\n", replyLabel+"Hello", nil)
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2 (the chat should go on after Ctrl-C)", n)
	}
	// The part of the reply that arrived ("Hello") stays in the conversation.
	equalTurns(t, turns(t, s, 1), "user: Tell me a long story", "assistant: Hello", "user: Thanks")
	if !strings.Contains(errOut, "Stopped. Claude will remember its reply up to here.") {
		t.Errorf("stderr %q", errOut)
	}
	want := replyLabel + "Hello\n\n" + replyLabel + okReply + "\n\n"
	if out != want {
		t.Errorf("stdout %q, want %q", out, want)
	}
}

func TestChatCtrlCBeforeAnyText(t *testing.T) {
	s := newAskEnv(t)
	s.api.blockStart = 1
	code, out, errOut := s.chatWithCtrlC(t, true, "Never mind\r"+keyUp+"\r"+keyCtrlD, replyLabel, nil)
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	// Nothing arrived, so the stopped message isn't kept; Up got it back.
	equalTurns(t, turns(t, s, 1), "user: Never mind")
	if !strings.Contains(errOut, "Stopped before Claude replied. Press Up") {
		t.Errorf("stderr %q", errOut)
	}
	if !strings.Contains(out, replyLabel+"\n") || !strings.HasSuffix(out, "Bye!\n") {
		t.Errorf("stdout %q", out)
	}
}

func TestChatCtrlCOnlyCaughtDuringReplies(t *testing.T) {
	s := newAskEnv(t)
	sig := &fakeInterrupts{}
	var out, errb strings.Builder
	code := RunEnv(Env{
		Stdin:  strings.NewReader("One\nTwo\n"),
		Stdout: &out, Stderr: &errb,
		Getenv:          func(k string) string { return s.env[k] },
		NewClient:       s.api.client,
		Now:             func() time.Time { return testNow },
		notifyInterrupt: sig.notify,
	})
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	if sig.listening != 2 || sig.c != nil {
		t.Errorf("listened %d times (want 2, once per reply); still listening: %v", sig.listening, sig.c != nil)
	}
}

func TestChatHelpMentionsStopping(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(true, "/help\r"+keyCtrlD)
	if !strings.Contains(out, "press Ctrl-C to stop the reply") {
		t.Errorf("help doesn't explain stopping a reply:\n%s", out)
	}
	_, _, errOut := s.chat(false, "", "chat", "--help")
	if !strings.Contains(errOut, "Ctrl-C to stop a reply") {
		t.Errorf("chat --help doesn't explain stopping a reply:\n%s", errOut)
	}
}

func TestChatTerminalOutputWrapsReplies(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chatWithCtrlC(t, false, "Hi\n", "", func(e *Env) {
		e.forceTerminal = true
		e.forceWidth = 30
	})
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	want := replyLabel + waitMarker + waitErase + "Hello! Old laptops\nstill work — café ☕ and\nemoji 👋.\nSecond line.\n\n"
	if out != want {
		t.Errorf("stdout\n%q\nwant\n%q", out, want)
	}
}

func TestAskTerminalOutput(t *testing.T) {
	s := newAskEnv(t)
	var out, errb strings.Builder
	code := RunEnv(Env{
		Args:   []string{"ask", "hi"},
		Stdout: &out, Stderr: &errb,
		Getenv:        func(k string) string { return s.env[k] },
		NewClient:     s.api.client,
		Now:           func() time.Time { return testNow },
		forceTerminal: true,
		forceWidth:    24,
	})
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	want := waitMarker + waitErase + "Hello! Old laptops\nstill work — café ☕\nand emoji 👋.\nSecond line.\n"
	if out.String() != want {
		t.Errorf("stdout\n%q\nwant\n%q", out.String(), want)
	}
}
