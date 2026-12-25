package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/chats"
)

// chatWith runs a chat like s.chat but lets the test adjust the Env.
func (s *setupEnv) chatWith(stdin string, adjust func(*Env), args ...string) (int, string, string) {
	var out, errb strings.Builder
	env := Env{
		Args:   args,
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:    func(k string) string { return s.env[k] },
		NewClient: s.api.client,
		Now:       func() time.Time { return testNow },
	}
	if adjust != nil {
		adjust(&env)
	}
	code := RunEnv(env)
	return code, out.String(), errb.String()
}

func (s *setupEnv) chatsDir() string { return filepath.Join(s.dir, "chats") }

func savedChats(t *testing.T, s *setupEnv) []string {
	t.Helper()
	l, err := chats.List(s.chatsDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range l {
		names = append(names, e.Name)
	}
	return names
}

func TestSlashSaveAndLoad(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "Hi\n/save Trip plans\n", "chat", "--system", "Be brief")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	p := filepath.Join(s.chatsDir(), "Trip plans.json")
	if !strings.Contains(out, "Saved 2 messages to "+p) {
		t.Errorf("save not reported:\n%s", out)
	}
	ch, err := chats.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Title != "Hi" || ch.System != "Be brief" || ch.Model != "claude-haiku-4-5-20251001" ||
		!ch.Created.Equal(testNow) || len(ch.Messages) != 2 || ch.Messages[1].Content[0].Text != okReply {
		t.Errorf("saved chat = %+v", ch)
	}

	// A later chat opens it and carries on where it left off.
	s2 := s
	code, out, errOut = s2.chat(false, "/load trip plans.json\nNext\n")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "Opened Trip plans (2 messages, saved ") {
		t.Errorf("open not reported:\n%s", out)
	}
	if !strings.Contains(out, "Instructions for Claude in this chat: Be brief") {
		t.Errorf("system not mentioned:\n%s", out)
	}
	if !strings.Contains(out, "The last exchange:\n"+chatPrompt+"Hi\n"+replyLabel+okReply+"\n") {
		t.Errorf("last exchange not shown:\n%s", out)
	}
	n := s.api.messageCount()
	equalTurns(t, turns(t, s, n-1), "user: Hi", "assistant: "+okReply, "user: Next")
	if sys := s.api.lastBody(t)["system"]; sys != "Be brief" {
		t.Errorf("loaded system = %v", sys)
	}
}

func TestSlashSaveWithoutNameThenUpdate(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "/save\nHow do I fix my wifi?\n/save\nMore\n/save\n")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "Nothing to save yet") {
		t.Errorf("empty save not refused:\n%s", out)
	}
	names := savedChats(t, s)
	if len(names) != 1 || names[0] != "2026-12-18 1200 How do I fix my wifi" {
		t.Fatalf("saved chats = %q", names)
	}
	ch, err := chats.Load(filepath.Join(s.chatsDir(), names[0]+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Messages) != 4 {
		t.Errorf("updated save holds %d messages, want 4", len(ch.Messages))
	}
	if strings.Count(out, "Type /save again later") != 1 {
		t.Errorf("first-save hint shown %d times", strings.Count(out, "Type /save again later"))
	}
	// A second unnamed chat with the same start doesn't overwrite it.
	s.chat(false, "How do I fix my wifi?\n/save\n")
	if names := savedChats(t, s); len(names) != 2 {
		t.Errorf("saved chats = %q", names)
	}
}

func TestSlashSaveToPath(t *testing.T) {
	s := newAskEnv(t)
	home := t.TempDir()
	s.env["HOME"] = home
	s.env["USERPROFILE"] = home
	code, out, errOut := s.chat(false, "Hi\n/save ~/usb/backup\n")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	p := filepath.Join(home, "usb", "backup.json")
	if _, err := chats.Load(p); err != nil {
		t.Fatalf("not saved to the path: %v\n%s", err, out)
	}
	code, _, errOut = s.chat(false, "/load "+p+"\nAgain\n")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	equalTurns(t, turns(t, s, s.api.messageCount()-1), "user: Hi", "assistant: "+okReply, "user: Again")
}

func TestSlashSaveReplaceNeedsConfirmation(t *testing.T) {
	s := newAskEnv(t)
	s.chat(false, "First\n/save notes\n")
	// Another conversation saved under the same name: asked first on a
	// terminal.
	code, out, _ := s.chat(true, "Second\r/save notes\r"+keyCtrlD)
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(out, "already a saved chat") {
		t.Errorf("no warning:\n%s", out)
	}
	ch, _ := chats.Load(filepath.Join(s.chatsDir(), "notes.json"))
	if ch.Messages[0].Content[0].Text != "First" {
		t.Fatalf("replaced without confirmation")
	}
	s.chat(true, "Second\r/save notes\r/save notes\r"+keyCtrlD)
	ch, _ = chats.Load(filepath.Join(s.chatsDir(), "notes.json"))
	if ch.Messages[0].Content[0].Text != "Second" {
		t.Errorf("not replaced after confirming")
	}
	// Something else typed in between cancels the confirmation.
	s.chat(true, "Third\r/save notes\r/cost\r/save notes\r"+keyCtrlD)
	ch, _ = chats.Load(filepath.Join(s.chatsDir(), "notes.json"))
	if ch.Messages[0].Content[0].Text != "Second" {
		t.Errorf("confirmation survived another command")
	}
	// Piped chats (scripts) don't ask.
	s.chat(false, "Fourth\n/save notes\n")
	ch, _ = chats.Load(filepath.Join(s.chatsDir(), "notes.json"))
	if ch.Messages[0].Content[0].Text != "Fourth" {
		t.Errorf("piped save didn't replace")
	}
}

func TestSlashNew(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.chat(false, "Hi\n/new\nAgain\n", "chat", "--system", "Be brief")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(out, "New conversation.") {
		t.Errorf("stdout:\n%s", out)
	}
	equalTurns(t, turns(t, s, 1), "user: Again")
	if s.api.lastBody(t)["system"] != "Be brief" {
		t.Errorf("--system lost after /new")
	}
}

func TestSlashNewAsksWhenUnsaved(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.chat(true, "Hi\r/new\rTwo\r"+keyCtrlD)
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(out, "This conversation isn't saved. Type /save to keep it, or /new again") {
		t.Errorf("no warning:\n%s", out)
	}
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: Two")

	s = newAskEnv(t)
	s.chat(true, "Hi\r/new\r/new\rTwo\r"+keyCtrlD)
	equalTurns(t, turns(t, s, 1), "user: Two")

	// Saved conversations go without asking; changed ones ask again.
	s = newAskEnv(t)
	_, out, _ = s.chat(true, "Hi\r/save a\r/new\rTwo\r/save\rMore\r/new\r"+keyCtrlD)
	equalTurns(t, turns(t, s, 1), "user: Two")
	if strings.Count(out, "aren't saved") != 1 || strings.Contains(out, "isn't saved") {
		t.Errorf("want exactly one warning, for the changed chat:\n%s", out)
	}
	if names := savedChats(t, s); len(names) != 2 {
		t.Errorf("saved chats = %q (the new conversation must not overwrite \"a\")", names)
	}
	if n := s.api.messageCount(); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

func TestSlashQuitNotesUnsaved(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(true, "Hi\r/quit\r")
	if !strings.Contains(out, "(This conversation wasn't saved.)") {
		t.Errorf("stdout:\n%s", out)
	}
	_, out, _ = s.chat(true, "Hi\r/save\r/quit\r")
	if strings.Contains(out, "saved.)") {
		t.Errorf("saved chat noted as unsaved:\n%s", out)
	}
}

func TestSlashLoadList(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.chat(false, "/load\n")
	if code != ExitOK || !strings.Contains(out, "No saved chats yet") {
		t.Fatalf("empty list:\n%s", out)
	}
	s.chat(false, "Old one\n/save old\n")
	s.chat(false, "New one\n/save new\n")
	old := filepath.Join(s.chatsDir(), "old.json")
	past := testNow.Add(-time.Hour)
	os.Chtimes(old, past, past)

	_, out, errOut := s.chat(false, "/load\n/load 2\nNext\n")
	if errOut != "" {
		t.Fatalf("stderr %q", errOut)
	}
	if !strings.Contains(out, "  1  ") || !strings.Contains(out, "new\n") || !strings.Contains(out, "  2  ") ||
		strings.Index(out, "new\n") > strings.Index(out, "old\n") {
		t.Errorf("list not newest first:\n%s", out)
	}
	equalTurns(t, turns(t, s, s.api.messageCount()-1), "user: Old one", "assistant: "+okReply, "user: Next")

	// A number works without the list being shown first.
	s.chat(false, "/load 1\nMore\n")
	equalTurns(t, turns(t, s, s.api.messageCount()-1), "user: New one", "assistant: "+okReply, "user: More")

	_, _, errOut = s.chat(false, "/load 9\n")
	if !strings.Contains(errOut, "no chat number 9") {
		t.Errorf("bad number: %q", errOut)
	}
	_, _, errOut = s.chat(false, "/load missing\n")
	if !strings.Contains(errOut, `no saved chat called "missing"`) {
		t.Errorf("missing chat: %q", errOut)
	}
}

func TestSlashLoadRefusesBadFile(t *testing.T) {
	s := newAskEnv(t)
	os.MkdirAll(s.chatsDir(), 0o700)
	os.WriteFile(filepath.Join(s.chatsDir(), "broken.json"), []byte(`{"format":"featherlight-chat","version":1,"messages":[{"role":"assistant","content":[{"type":"text","text":"x"}]}]}`), 0o600)
	code, _, errOut := s.chat(false, "Hi\n/load broken\nAgain\n")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(errOut, "couldn't open the chat") || !strings.Contains(errOut, "broken.json") {
		t.Errorf("stderr %q", errOut)
	}
	// The current conversation is untouched.
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: Again")
}

func TestSlashLoadSwitchesModelAndCleansText(t *testing.T) {
	s := newAskEnv(t)
	ch := &chats.Chat{
		Model:   "claude-sonnet-4-5-20250929",
		Created: testNow, Updated: testNow,
		Messages: []api.Message{api.UserText("evil"), api.AssistantText("bad \x1b]0;pwned\x07 title")},
	}
	if err := chats.Save(filepath.Join(s.chatsDir(), "evil.json"), ch); err != nil {
		t.Fatal(err)
	}
	code, out, _ := s.chatWith("/load evil\nNext\n", func(e *Env) { e.forceTerminal = true; e.forceWidth = 80 })
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if strings.ContainsRune(out, '\x1b') || strings.ContainsRune(out, '\x07') {
		t.Errorf("control characters from a saved chat reached the terminal: %q", out)
	}
	if !strings.Contains(out, "Using claude-sonnet-4-5-20250929, the model this chat was saved with") {
		t.Errorf("model switch not reported:\n%s", out)
	}
	if m := s.api.lastBody(t)["model"]; m != "claude-sonnet-4-5-20250929" {
		t.Errorf("model sent = %v", m)
	}
}

func TestSlashModel(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "/model\n/model sonnet\nHi\n/model sonnet\n/model nonsense\n/model claude-new-model-9\nAgain\n")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "claude-haiku-4-5-20251001") || !strings.Contains(out, "* = in use") {
		t.Errorf("model list not shown:\n%s", out)
	}
	if !strings.Contains(out, "Now using Claude Sonnet 4.5 (claude-sonnet-4-5-20250929) for this chat") {
		t.Errorf("switch not reported:\n%s", out)
	}
	if !strings.Contains(out, "Already using Claude Sonnet 4.5") {
		t.Errorf("same model not noticed:\n%s", out)
	}
	if !strings.Contains(errOut, `no model matches "nonsense"`) {
		t.Errorf("bad model: %q", errOut)
	}
	if m := s.api.body(t, 0)["model"]; m != "claude-sonnet-4-5-20250929" {
		t.Errorf("first request model = %v", m)
	}
	if m := s.api.lastBody(t)["model"]; m != "claude-new-model-9" {
		t.Errorf("full ID not used as typed: %v", m)
	}
	// The conversation went on across the switch.
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: Again")
	// The saved default didn't change.
	if b, err := os.ReadFile(filepath.Join(s.dir, "config.json")); err == nil && strings.Contains(string(b), "sonnet") {
		t.Errorf("/model changed the saved default: %s", b)
	}
}

func TestSlashCost(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(false, "/cost\nHi\nAgain\n/usage\n")
	if !strings.Contains(out, "No tokens used yet") {
		t.Errorf("empty cost:\n%s", out)
	}
	// stream_ok.sse reports 12 input and 21 output tokens per reply.
	// Haiku 4.5 costs $1 / $5 per million: 24*1 + 42*5 = $0.000234.
	for _, want := range []string{"(2 replies)", "sent to Claude:    24", "written by Claude: 42",
		"estimated cost:    $0.0002", "Last reply: 12 sent, 21 written, about $0.0001.",
		"$1 per million tokens sent, $5 per million written", "This month on this computer: about $0.0002"} {
		if !strings.Contains(out, want) {
			t.Errorf("cost output lacks %q:\n%s", want, out)
		}
	}
	// /new doesn't reset what was spent.
	_, out, _ = s.chat(false, "Hi\n/new\n/cost\n")
	if !strings.Contains(out, "(1 reply)") {
		t.Errorf("after /new:\n%s", out)
	}
}

func TestGroupDigits(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234"} {
		if got := groupDigits(n); got != want {
			t.Errorf("groupDigits(%d) = %q", n, got)
		}
	}
}

func TestSlashClear(t *testing.T) {
	s := newAskEnv(t)
	cleared := 0
	code, out, _ := s.chatWith("Hi\n/clear\n/cls\nAgain\n", func(e *Env) { e.clearScreen = func() { cleared++ } })
	if code != ExitOK || cleared != 2 {
		t.Fatalf("code %d, cleared %d times", code, cleared)
	}
	// The conversation goes on.
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: Again")
	// Piped output gets no escape codes.
	_, out, _ = s.chat(false, "/clear\n")
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("escape codes in piped output: %q", out)
	}
}

func TestSlashDoubleSlashSendsMessage(t *testing.T) {
	s := newAskEnv(t)
	s.chat(false, "//help me\n")
	equalTurns(t, turns(t, s, 0), "user: /help me")
}

func TestSlashUnknownSuggests(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(false, "/sav\n")
	if !strings.Contains(out, "Unknown command /sav. Did you mean /save?") {
		t.Errorf("stdout:\n%s", out)
	}
}
