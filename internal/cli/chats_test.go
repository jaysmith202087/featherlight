package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/chats"
)

// saveTestChat writes a chat called name to s's chats folder, last changed
// age ago, and returns its path.
func saveTestChat(t *testing.T, s *setupEnv, name, model string, age time.Duration, pairs ...string) string {
	t.Helper()
	var msgs []api.Message
	for i, p := range pairs {
		if i%2 == 0 {
			msgs = append(msgs, api.UserText(p))
		} else {
			msgs = append(msgs, api.AssistantText(p))
		}
	}
	p := filepath.Join(s.chatsDir(), name+chats.Ext)
	ch := &chats.Chat{Title: pairs[0], Model: model, Created: testNow.Add(-age), Updated: testNow.Add(-age), Messages: msgs}
	if err := chats.Save(p, ch); err != nil {
		t.Fatal(err)
	}
	mt := time.Now().Add(-age)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChatsListEmpty(t *testing.T) {
	s := newSetupEnv(t) // no API key needed
	code, out, errOut := s.chat(false, "", "chats")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "No saved chats yet (they go in "+s.chatsDir()+")") {
		t.Errorf("out = %q", out)
	}
}

func TestChatsList(t *testing.T) {
	s := newSetupEnv(t)
	saveTestChat(t, s, "Old one", "", 48*time.Hour, "a", "b")
	saveTestChat(t, s, "Newest", "", time.Hour, "c", "d")
	if isWindows() {
		t.Skip("Windows refuses control characters in file names")
	}
	// Control characters in a name are shown as "?".
	saveTestChat(t, s, "Middle\x1bx", "", 24*time.Hour, "e", "f")
	code, out, errOut := s.chat(false, "", "chats")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	i1, i2, i3 := strings.Index(out, "1  "), strings.Index(out, "Middle?x"), strings.Index(out, "Old one")
	if !(strings.Contains(out, "  1  ") && strings.Index(out, "Newest") < i2 && i2 < i3 && i1 >= 0) {
		t.Errorf("not newest first, or control character shown:\n%s", out)
	}
	if !strings.Contains(out, " B  Newest\n") {
		t.Errorf("size column missing:\n%s", out)
	}
	if !strings.Contains(out, "featherlight chats open <number or name>") {
		t.Errorf("no hint:\n%s", out)
	}
	// "list" and "ls" are the same.
	if _, out2, _ := s.chat(false, "", "chats", "ls"); out2 != out {
		t.Errorf("chats ls differs:\n%s", out2)
	}
}

func TestChatsListAll(t *testing.T) {
	s := newSetupEnv(t)
	for i := 0; i < maxListed+3; i++ {
		saveTestChat(t, s, fmt.Sprintf("chat %02d", i), "", time.Duration(i+1)*time.Minute, "q", "a")
	}
	_, out, _ := s.chat(false, "", "chats")
	if !strings.Contains(out, "... and 3 older ones ('featherlight chats --all' lists them)") || strings.Contains(out, "chat 22") {
		t.Errorf("not cut at %d:\n%s", maxListed, out)
	}
	_, out, _ = s.chat(false, "", "chats", "--all")
	if !strings.Contains(out, "23  ") || !strings.Contains(out, "chat 22") || strings.Contains(out, "older ones") {
		t.Errorf("--all doesn't list everything:\n%s", out)
	}
}

func TestChatsUsage(t *testing.T) {
	s := newSetupEnv(t)
	for _, args := range [][]string{{"chats", "frobnicate"}, {"chats", "show"}, {"chats", "export"}, {"chats", "open"}, {"chats", "list", "x"}} {
		code, _, errOut := s.chat(false, "", args...)
		if code != ExitUsage || errOut == "" {
			t.Errorf("%v: code %d, stderr %q", args, code, errOut)
		}
	}
	code, out, _ := s.chat(false, "", "chats", "--help")
	if code != ExitOK || !strings.Contains(out, "featherlight chats export <chat> [file]") {
		t.Errorf("help: %d %q", code, out)
	}
	_, out, _ = s.chat(false, "", "help")
	if !strings.Contains(out, "chats    List, read, export and reopen saved chats") {
		t.Errorf("main help doesn't list chats:\n%s", out)
	}
}

func TestChatsShow(t *testing.T) {
	s := newSetupEnv(t)
	saveTestChat(t, s, "Trip", "claude-haiku-4-5-20251001", time.Hour, "Where to?", "Try **Lisbon**.")
	for _, arg := range []string{"1", "trip", "TRIP.json"} {
		code, out, errOut := s.chat(false, "", "chats", "show", arg)
		if code != ExitOK || errOut != "" {
			t.Fatalf("%s: code %d, stderr %q", arg, code, errOut)
		}
		if !strings.HasPrefix(out, "# Where to?\n") || !strings.Contains(out, "## Claude\n\nTry **Lisbon**.\n") || strings.Contains(out, "\r") {
			t.Errorf("%s: out =\n%s", arg, out)
		}
	}
	code, _, errOut := s.chat(false, "", "chats", "show", "nope")
	if code != ExitError || !strings.Contains(errOut, `there is no saved chat called "nope"`) {
		t.Errorf("missing chat: %d %q", code, errOut)
	}
	code, _, errOut = s.chat(false, "", "chats", "show", "7")
	if code != ExitError || !strings.Contains(errOut, "there is no chat number 7; the list has 1") {
		t.Errorf("bad number: %d %q", code, errOut)
	}
}

func TestChatsShowDamagedFile(t *testing.T) {
	s := newSetupEnv(t)
	os.MkdirAll(s.chatsDir(), 0o700)
	os.WriteFile(filepath.Join(s.chatsDir(), "bad.json"), []byte(`{"format":"featherlight-chat","version":1,"messages":[{"role":"assistant","content":[{"type":"text","text":"x"}]}]}`), 0o600)
	code, _, errOut := s.chat(false, "", "chats", "show", "bad")
	if code != ExitError || !strings.Contains(errOut, "couldn't open the chat") || !strings.Contains(errOut, "should be from you") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestChatsExport(t *testing.T) {
	s := newSetupEnv(t)
	p := saveTestChat(t, s, "Trip", "", time.Hour, "Where to?", "Lisbon.")
	code, out, errOut := s.chat(false, "", "chats", "export", "1")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	md := strings.TrimSuffix(p, ".json") + ".md"
	if out != "Exported 2 messages to "+md+"\n" {
		t.Errorf("out = %q", out)
	}
	b, err := os.ReadFile(md)
	if err != nil || !strings.Contains(string(b), "## You") {
		t.Fatalf("export file: %v %q", err, b)
	}
	if fi, _ := os.Stat(md); fi.Mode().Perm()&0o077 != 0 && !isWindows() {
		t.Errorf("export readable by others: %v", fi.Mode())
	}

	// To a path of the user's choosing, ".md" added; ~ is the home folder.
	home := t.TempDir()
	s.env["HOME"], s.env["USERPROFILE"] = home, home
	code, out, errOut = s.chat(false, "", "chats", "export", "trip", "~/notes/trip")
	want := filepath.Join(home, "notes", "trip.md")
	if code != ExitOK || out != "Exported 2 messages to "+want+"\n" {
		t.Fatalf("code %d, out %q, stderr %q", code, out, errOut)
	}
	// Never over a chat file.
	code, _, errOut = s.chat(false, "", "chats", "export", "trip", p)
	if code != ExitError || !strings.Contains(errOut, "use a .md name") {
		t.Errorf("export over the .json: %d %q", code, errOut)
	}
	if _, err := chats.Load(p); err != nil {
		t.Errorf("chat file damaged: %v", err)
	}
	// Not over a folder either.
	os.Mkdir(filepath.Join(home, "dir.md"), 0o700)
	code, _, errOut = s.chat(false, "", "chats", "export", "trip", filepath.Join(home, "dir.md"))
	if code != ExitError || !strings.Contains(errOut, "is a folder") {
		t.Errorf("export over a folder: %d %q", code, errOut)
	}
}

func isWindows() bool { return os.PathSeparator == '\\' }

func TestChatContinue(t *testing.T) {
	s := newAskEnv(t)
	saveTestChat(t, s, "Older", "", 48*time.Hour, "old q", "old a")
	p := saveTestChat(t, s, "Newer", "", time.Hour, "Where to?", "Lisbon.")
	code, out, errOut := s.chat(false, "And food?\n/save\n", "chat", "--continue")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "Opened Newer (2 messages") || !strings.Contains(out, replyLabel+"Lisbon.\n") {
		t.Errorf("open not shown:\n%s", out)
	}
	equalTurns(t, turns(t, s, 0), "user: Where to?", "assistant: Lisbon.", "user: And food?")
	// /save updates the file it came from.
	if !strings.Contains(out, "Saved 4 messages to "+p) {
		t.Errorf("not saved back to the same file:\n%s", out)
	}
	// The same through 'chats continue'.
	code, out, _ = s.chat(false, "", "chats", "continue")
	if code != ExitOK || !strings.Contains(out, "Opened Newer (4 messages") {
		t.Errorf("chats continue: %d\n%s", code, out)
	}
}

func TestChatResume(t *testing.T) {
	s := newAskEnv(t)
	saveTestChat(t, s, "Trip", "claude-opus-4-1-20250805", time.Hour, "Where to?", "Lisbon.")
	saveTestChat(t, s, "Other", "", 2*time.Hour, "x", "y")
	code, out, errOut := s.chat(false, "More\n", "chat", "--resume", "trip")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if got := s.api.lastBody(t)["model"]; got != "claude-opus-4-1-20250805" {
		t.Errorf("model = %v, want the chat's own", got)
	}
	if !strings.Contains(out, "Using claude-opus-4-1-20250805, the model this chat was saved with.") {
		t.Errorf("model switch not said:\n%s", out)
	}
	// --model wins over the saved model; --system replaces the saved one.
	code, out, errOut = s.chat(false, "More\n", "chat", "--resume", "1", "--model", "claude-sonnet-4-5-20250929", "--system", "Be brief")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	body := s.api.lastBody(t)
	if body["model"] != "claude-sonnet-4-5-20250929" || body["system"] != "Be brief" {
		t.Errorf("model %v, system %v", body["model"], body["system"])
	}
	if !strings.Contains(out, "Using the --system instructions instead of the saved ones.") {
		t.Errorf("system note missing:\n%s", out)
	}
	// 'chats open 2' is chat --resume 2.
	code, out, _ = s.chat(false, "", "chats", "open", "2")
	if code != ExitOK || !strings.Contains(out, "Opened Other (2 messages") {
		t.Errorf("chats open: %d\n%s", code, out)
	}
}

func TestChatResumeProblems(t *testing.T) {
	s := newAskEnv(t)
	code, _, errOut := s.chat(false, "", "chat", "--continue")
	if code != ExitError || !strings.Contains(errOut, "there are no saved chats to continue yet") {
		t.Errorf("continue with none: %d %q", code, errOut)
	}
	code, _, errOut = s.chat(false, "", "chat", "--resume", "nope")
	if code != ExitError || !strings.Contains(errOut, `there is no saved chat called "nope"`) {
		t.Errorf("missing: %d %q", code, errOut)
	}
	code, _, errOut = s.chat(false, "", "chat", "--resume", "x", "--continue")
	if code != ExitUsage || !strings.Contains(errOut, "not both") {
		t.Errorf("both: %d %q", code, errOut)
	}
	if s.api.messageCount() != 0 {
		t.Error("API called")
	}
}

func TestSlashExport(t *testing.T) {
	s := newAskEnv(t)
	// Not saved: an export named from the date and first words.
	code, out, errOut := s.chat(false, "/export\nHi there\n/export\n", "chat")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	md := filepath.Join(s.chatsDir(), "2026-12-18 1200 Hi there.md")
	if !strings.Contains(out, "Nothing to export yet") || !strings.Contains(out, "Exported 2 messages as Markdown to "+md) {
		t.Errorf("out:\n%s", out)
	}
	if !strings.Contains(out, "Type /save to keep the conversation") {
		t.Errorf("no hint that the export isn't a save:\n%s", out)
	}
	b, err := os.ReadFile(md)
	if err != nil || !strings.HasPrefix(string(b), "# Hi there") {
		t.Fatalf("export: %v %q", err, b)
	}
	if l := savedChats(t, s); len(l) != 0 {
		t.Errorf("/export saved a chat file: %v", l)
	}

	// Saved: next to the chat file.
	_, out, _ = s.chat(false, "Hi\n/save Trip\n/export\n", "chat")
	if !strings.Contains(out, "Exported 2 messages as Markdown to "+filepath.Join(s.chatsDir(), "Trip.md")) ||
		strings.Contains(out, "Type /save to keep") {
		t.Errorf("out:\n%s", out)
	}

	// A name that's taken asks first; the same command again replaces it.
	_, out, _ = s.chat(true, "Hi\r/export Trip\r/export Trip\r/export Trip\r"+keyCtrlD, "chat")
	if strings.Count(out, "There is already a file at") != 1 || strings.Count(out, "Exported 2 messages") != 2 {
		t.Errorf("confirmation:\n%s", out)
	}
}

func TestAutosave(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "", "setup", "--autosave", "on")
	if code != ExitOK || !strings.Contains(out, "Autosave is on") {
		t.Fatalf("setup: %d %q %q", code, out, errOut)
	}
	_, out, _ = s.chat(false, "", "setup", "--show")
	if !strings.Contains(out, "Autosave:        on") {
		t.Errorf("--show:\n%s", out)
	}

	code, out, errOut = s.chat(false, "Hi\nNext\n", "chat")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if l := savedChats(t, s); len(l) != 1 || l[0] != "2026-12-18 1200 Hi" {
		t.Fatalf("saved = %v", l)
	}
	ch, err := chats.Load(filepath.Join(s.chatsDir(), "2026-12-18 1200 Hi.json"))
	if err != nil || len(ch.Messages) != 4 {
		t.Fatalf("autosaved chat: %v %+v", err, ch)
	}
	if strings.Contains(out, "isn't saved") {
		t.Errorf("warned about unsaved changes with autosave on:\n%s", out)
	}

	// /save <name> moves the autosaved chat rather than copying it.
	_, out, _ = s.chat(false, "Hello\n/save Trip\nMore\n", "chat")
	if l := savedChats(t, s); len(l) != 2 || !contains(l, "Trip") || !contains(l, "2026-12-18 1200 Hi") {
		t.Errorf("saved = %v (the autosaved 'Hello' chat should have become Trip)", l)
	}
	ch, err = chats.Load(filepath.Join(s.chatsDir(), "Trip.json"))
	if err != nil || len(ch.Messages) != 4 {
		t.Errorf("Trip should hold 4 messages (autosaved after More): %v %+v", err, ch)
	}

	// --continue picks up the newest and keeps saving into it.
	_, _, errOut = s.chat(false, "Again\n", "chat", "--continue")
	ch, _ = chats.Load(filepath.Join(s.chatsDir(), "Trip.json"))
	if errOut != "" || ch == nil || len(ch.Messages) != 6 {
		t.Errorf("continue + autosave: %q %+v", errOut, ch)
	}

	code, out, _ = s.chat(false, "", "setup", "--autosave", "off")
	if code != ExitOK || !strings.Contains(out, "Autosave is off") {
		t.Errorf("off: %d %q", code, out)
	}
	s.chat(false, "Unsaved\n", "chat")
	if l := savedChats(t, s); len(l) != 2 {
		t.Errorf("saved with autosave off: %v", l)
	}
}

func TestAutosaveFailureReportedOnce(t *testing.T) {
	s := newAskEnv(t)
	s.chat(false, "", "setup", "--autosave", "on")
	// A file where the chats folder should be makes every save fail.
	if err := os.WriteFile(s.chatsDir(), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := s.chat(false, "Hi\nNext\n", "chat")
	if code != ExitOK || strings.Count(errOut, "autosave failed") != 1 {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
	if s.api.messageCount() != 2 {
		t.Errorf("the chat should go on: %d calls", s.api.messageCount())
	}
}

func TestSetupAutosaveUsage(t *testing.T) {
	s := newSetupEnv(t)
	code, _, errOut := s.chat(false, "", "setup", "--autosave", "maybe")
	if code != ExitUsage || !strings.Contains(errOut, "takes on or off") {
		t.Errorf("%d %q", code, errOut)
	}
	code, _, _ = s.chat(false, "", "setup", "--autosave", "on", "--show")
	if code != ExitUsage {
		t.Errorf("two actions: %d", code)
	}
	_, out, _ := s.chat(false, "", "setup", "--show")
	if !strings.Contains(out, "Autosave:        off") {
		t.Errorf("default should be off:\n%s", out)
	}
}

func TestResolveChat(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "3.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(dir, "Trip Plans.json"), []byte("{}"), 0o600)
	listed := []chats.Entry{{Name: "a", Path: "/x/a.json"}}
	if p, err := resolveChat(dir, "", "1", listed); err != nil || p != "/x/a.json" {
		t.Errorf("number: %q %v", p, err)
	}
	if p, err := resolveChat(dir, "", "3", listed); err != nil || p != filepath.Join(dir, "3.json") {
		t.Errorf("chat called 3: %q %v", p, err)
	}
	if p, _ := resolveChat(dir, "", "trip plans", nil); p != filepath.Join(dir, "Trip Plans.json") {
		t.Errorf("any case: %q", p)
	}
	if _, err := resolveChat(dir, "", " ", nil); err == nil {
		t.Error("blank accepted")
	}
	if _, err := resolveChat(t.TempDir(), "", "1", nil); err == nil || !strings.Contains(err.Error(), "no saved chats yet") {
		t.Errorf("empty folder: %v", err)
	}
}

func TestSizeLabel(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 999: "999 B", 1000: "1 KB", 14_400: "14 KB", 2_345_678: "2.3 MB"} {
		if got := sizeLabel(n); got != want {
			t.Errorf("sizeLabel(%d) = %q, want %q", n, got, want)
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
