package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
)

func TestChatRetriesBusyAPI(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages = 4, 2
	code, out, errOut := s.chat(false, "Hi\nAgain\n")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 4 || len(s.api.waits) != 2 {
		t.Fatalf("%d requests, waits %v; want 4 and 2 waits", n, s.api.waits)
	}
	if want := replyLabel + okReply + "\n\n" + replyLabel + okReply + "\n\n"; out != want {
		t.Errorf("stdout %q, want %q", out, want)
	}
	if !strings.Contains(errOut, "(Claude is busy. Trying again in 2 seconds, try 2 of 4.)") ||
		!strings.Contains(errOut, ", try 3 of 4.)") || strings.Contains(errOut, "featherlight:") {
		t.Errorf("stderr %q", errOut)
	}
	// The conversation holds each message once.
	equalTurns(t, turns(t, s, 3), "user: Hi", "assistant: "+okReply, "user: Again")
}

func TestChatGivesUpAfterRetries(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages = 3, 3
	_, _, errOut := s.chat(true, "Lost\r"+keyUp+"\r"+keyCtrlD)
	if !strings.Contains(errOut, "overloaded") || !strings.Contains(errOut, "(Tried 3 times.)") || !strings.Contains(errOut, "Press Up") {
		t.Errorf("stderr %q", errOut)
	}
	equalTurns(t, turns(t, s, 3), "user: Lost")
}

func TestChatRetryStatusOnTerminal(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages, s.api.failStatus = 4, 1, 429
	var out, errb lockedBuffer
	code := RunEnv(Env{
		Stdin:  strings.NewReader("Hi\n"),
		Stdout: &out, Stderr: &errb,
		Getenv:        func(k string) string { return s.env[k] },
		NewClient:     s.api.client,
		Now:           func() time.Time { return testNow },
		forceTerminal: true, forceWidth: 80,
	})
	if code != ExitOK || errb.String() != "" {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "Rate limit reached. Trying again in 2 seconds, try 2 of 4") {
		t.Errorf("no status: %q", out.String())
	}
	// What is left on screen shows no trace of it.
	if got := screen(out.String()); got != "Claude: "+okReply+"\n\n" {
		t.Errorf("screen %q", got)
	}
}

// screen plays s back on a one-column-per-character terminal that knows
// backspace, dropping trailing spaces as nobody can see them.
func screen(s string) string {
	var lines []string
	var line []rune
	col := 0
	end := func() { lines = append(lines, strings.TrimRight(string(line), " ")); line, col = nil, 0 }
	for _, r := range s {
		switch r {
		case '\n':
			end()
		case '\b':
			if col > 0 {
				col--
			}
		default:
			if col < len(line) {
				line[col] = r
			} else {
				line = append(line, r)
			}
			col++
		}
	}
	end()
	return strings.Join(lines, "\n")
}

func TestReplyStatusFitsTheLine(t *testing.T) {
	texts := retryStatus(api.Retry{Err: &api.APIError{StatusCode: 529}, Wait: 4 * time.Second, Try: 2, Attempts: 4})
	for width, want := range map[int]string{0: texts[0], 80: texts[0], 50: texts[1], 30: texts[2], 21: waitMarker} {
		var b strings.Builder
		r := newReplyWriter(&b, true, width, 8)
		r.start()
		if !r.status(texts...) {
			t.Fatal("status refused on a terminal")
		}
		if got := screen(b.String()); got != want {
			t.Errorf("width %d: %q, want %q", width, got, want)
		}
		r.start() // the next try
		if got := screen(b.String()); got != waitMarker {
			t.Errorf("width %d: next try shows %q", width, got)
		}
		if r.wrote() {
			t.Error("a status counts as reply text")
		}
	}
	if newReplyWriter(&strings.Builder{}, false, 0, 0).status("x") {
		t.Error("status claimed to show on a pipe")
	}
}

func TestChatCtrlCDuringRetryWait(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages = 4, 1
	s.api.blocked = nil
	sig := &fakeInterrupts{}
	s.api.onWait = func(ctx context.Context) error {
		sig.press(t)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return errors.New("Ctrl-C didn't end the wait")
		}
	}
	var out, errb lockedBuffer
	code := RunEnv(Env{
		Stdin:  strings.NewReader("Never mind\nHi\n"),
		Stdout: &out, Stderr: &errb,
		Getenv:          func(k string) string { return s.env[k] },
		NewClient:       s.api.client,
		Now:             func() time.Time { return testNow },
		notifyInterrupt: sig.notify,
	})
	if code != ExitOK || !strings.Contains(errb.String(), "(Stopped before Claude replied.)") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	equalTurns(t, turns(t, s, 1), "user: Hi")
}

func TestChatDoesNotRetryHalfShownReply(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts = 4
	s.api.stream = "stream_cut.sse"
	_, _, errOut := s.chat(false, "One\n")
	if n := s.api.messageCount(); n != 1 {
		t.Errorf("%d requests, want 1: part of the reply was on screen", n)
	}
	if !strings.Contains(errOut, "incomplete") || strings.Contains(errOut, "Tried") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestReplyCutBeforeTextIsRetriedAndCounted(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.cutBeforeText = 4, 1
	code, out, errOut := s.chat(false, "Hi\n/cost\n")
	if code != ExitOK || !strings.HasPrefix(out, replyLabel+okReply+"\n") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !strings.Contains(errOut, "The connection dropped. Trying again") {
		t.Errorf("stderr %q", errOut)
	}
	// 12 tokens in for each of the two tries, but one reply.
	if !strings.Contains(out, "24") || !strings.Contains(out, "1 reply") {
		t.Errorf("/cost doesn't count the lost try: %q", out)
	}
}

func TestChatRetryKeepsCacheFallback(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages, s.api.refuseCache = 4, 1, true
	code, out, errOut := s.chat(false, "Hi\n")
	if code != ExitOK || !strings.Contains(out, okReply) || !strings.Contains(errOut, "turned down prompt caching") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if n := s.api.messageCount(); n != 3 { // busy, cache refused, sent without
		t.Errorf("%d requests, want 3", n)
	}
}

func TestAskRetries(t *testing.T) {
	for _, args := range [][]string{{"hi"}, {"--no-stream", "hi"}} {
		s := newAskEnv(t)
		s.api.attempts, s.api.failMessages = 4, 1
		code, out, errOut := s.ask("", args...)
		if code != ExitOK || !strings.HasPrefix(out, "Hello!") {
			t.Errorf("%v: code %d stdout %q", args, code, out)
		}
		// Notes stay off stdout, so "ask ... > file" holds just the answer.
		if strings.Contains(out, "Trying") || !strings.Contains(errOut, "(Claude is busy. Trying again") {
			t.Errorf("%v: stdout %q stderr %q", args, out, errOut)
		}
	}
}

func TestAskRetriesOption(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages = 4, 100
	if code, _, errOut := s.ask("", "--retries", "0", "hi"); code != ExitError || strings.Contains(errOut, "Trying") || strings.Contains(errOut, "Tried") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Errorf("--retries 0 sent %d requests", n)
	}
	if _, _, errOut := s.ask("", "hi", "--retries=1"); !strings.Contains(errOut, "(Tried 2 times.)") {
		t.Errorf("stderr %q", errOut)
	}
	for _, bad := range []string{"-1", "11", "x"} {
		if code, _, _ := s.ask("", "--retries", bad, "hi"); code != ExitUsage {
			t.Errorf("--retries %s: code %d", bad, code)
		}
	}
}

func TestAskOfflineTriesAgainThenExplains(t *testing.T) {
	s := newAskEnv(t)
	s.api.down, s.api.attempts = true, 4
	code, _, errOut := s.ask("", "--model", "claude-haiku-4-5", "hi")
	if code != ExitError || len(s.api.waits) != 3 || !strings.Contains(errOut, "(Tried 4 times.)") {
		t.Errorf("code %d waits %v stderr %q", code, s.api.waits, errOut)
	}
}

func TestAskCountsCutReply(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_cut.sse"
	s.ask("", "hi")
	if l := s.ledger(t); len(l.Months) != 1 {
		t.Errorf("a cut-off reply's tokens weren't counted: %+v", l)
	}
}
