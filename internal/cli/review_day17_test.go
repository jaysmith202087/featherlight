package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// Tests for the problems found in the Day 17 review of the terminal chat.

// A message that fails must not leave the conversation trimmed: the big
// message that caused the trim is gone, so Claude should still see the
// older ones with the next message.
func TestFailedMessageDoesNotTrimForGood(t *testing.T) {
	s := newAskEnv(t)
	s.setConfig(t, func(c *config.Config) { c.ContextBudget = 2000 })
	big := strings.Repeat("word ", 2000)
	// The big message is turned down; then a short one goes through.
	s.chatWith("first\nsecond\n"+big+"\nshort\n", func(env *Env) {
		n := 0
		inner := env.Stderr
		env.Stderr = writerFunc(func(p []byte) (int, error) {
			// The trim note comes just before the request is sent.
			if strings.Contains(string(p), "over the 2,000-token budget on its own") {
				if n++; n == 1 {
					s.api.mu.Lock()
					s.api.failMessages = 1
					s.api.mu.Unlock()
				}
			}
			return inner.Write(p)
		})
	})
	if n := s.api.messageCount(); n != 4 {
		t.Fatalf("%d requests, want 4", n)
	}
	if s.api.body(t, 2) != nil {
		t.Fatal("the big message wasn't the one that failed")
	}
	got := turns(t, s, 3)
	if len(got) != 5 || !strings.Contains(got[0], "first") {
		t.Errorf("after a failed big message Claude was sent %d messages, want all 5: %.200q", len(got), got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Opening another chat must not carry over "this file is my own export, so
// overwrite it without asking".
func TestExportAsksAfterLoadingAnotherChat(t *testing.T) {
	s := newAskEnv(t)
	saveTestChat(t, s, "other", "", time.Hour, "other question", "other answer")
	_, out, _ := s.chat(true, "Hello\r/save mine\r/export notes\r/load other\r/export notes\r/quit\r")
	if !strings.Contains(out, "There is already a file at") {
		t.Errorf("replaced another chat's export without asking:\n%s", out)
	}
	b, err := os.ReadFile(filepath.Join(s.chatsDir(), "notes.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "other question") {
		t.Error("the first chat's export was overwritten")
	}
}

// Naming an autosaved chat removes the file autosave picked, but not when
// both names are the same file (another spelling of the path, or only a
// change of case on Windows and macOS).
func TestSaveKeepsFileWhenNameIsTheSameFile(t *testing.T) {
	if isWindows() {
		t.Skip("needs symlinks")
	}
	s := newAskEnv(t)
	s.setConfig(t, func(c *config.Config) { c.Autosave = true })
	if err := os.MkdirAll(s.chatsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(s.chatsDir(), link); err != nil {
		t.Fatal(err)
	}
	name := chats.AutoName(testNow, "Hello")
	_, out, errOut := s.chatWith("Hello\n/save "+filepath.Join(link, name)+"\n", func(env *Env) {
		env.Now = func() time.Time { return testNow }
	})
	if !strings.Contains(out, "Saved 2 messages") {
		t.Fatalf("not saved: %q %q", out, errOut)
	}
	if got := savedChats(t, s); len(got) != 1 {
		t.Errorf("the chat was deleted right after saving it; files: %v", got)
	}
}

// Names with spaces work without quotes, as they do in the chat itself
// (autosave always makes names with spaces).
func TestChatsNamesWithSpaces(t *testing.T) {
	s := newAskEnv(t)
	saveTestChat(t, s, "Trip plans", "", time.Hour, "Where to?", "Lisbon.")
	code, out, errOut := s.chat(false, "", "chats", "show", "trip", "plans")
	if code != ExitOK || !strings.Contains(out, "Lisbon.") {
		t.Errorf("show: %d %q %q", code, out, errOut)
	}
	code, out, errOut = s.chat(false, "", "chats", "open", "trip", "plans", "--system", "Be brief")
	if code != ExitOK || !strings.Contains(out, "Opened Trip plans") || !strings.Contains(out, "Using the --system") {
		t.Errorf("open: %d %q %q", code, out, errOut)
	}
	code, _, errOut = s.chat(false, "", "chat", "--resume", "trip", "plans")
	if code != ExitUsage || !strings.Contains(errOut, `--resume "trip plans"`) {
		t.Errorf("--resume without quotes should say to add them: %d %q", code, errOut)
	}
}

// Quotes around a name aren't part of it.
func TestQuotedNames(t *testing.T) {
	s := newAskEnv(t)
	_, out, errOut := s.chat(false, "Hi\n/save \"Trip plans\"\n/export 'For Mum.md'\n/load \"trip plans\"\n")
	if errOut != "" || !strings.Contains(out, "Opened Trip plans") {
		t.Errorf("out %q, stderr %q", out, errOut)
	}
	for _, f := range []string{"Trip plans.json", "For Mum.md"} {
		if !fileExists(filepath.Join(s.chatsDir(), f)) {
			t.Errorf("no %s", f)
		}
	}
}

// A piped line over the limit is refused, not cut and sent.
func TestPipedLineTooLongIsNotSent(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, strings.Repeat("é", MaxChatLine/2+10)+"\nHi\n")
	if code != ExitOK {
		t.Fatal(code)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Fatalf("%d messages sent, want only the short one", n)
	}
	equalBlocks(t, blocks(t, s, 0), "Hi")
	if !strings.Contains(errOut, "too long") || strings.Contains(out, "too long") {
		t.Errorf("the note belongs on stderr: out %.200q, stderr %.200q", out, errOut)
	}
}

// A reply that failed before Claude read anything isn't a reply: /cost
// shouldn't count it.
func TestFailureWithoutTokensIsNotCounted(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_error_first.sse"
	_, out, errOut := s.chat(false, "Hi\n/cost\n")
	if errOut == "" {
		t.Fatal("the reply didn't fail")
	}
	if !strings.Contains(out, "No tokens used yet") {
		t.Errorf("/cost counted a failed request:\n%s", out)
	}
}
