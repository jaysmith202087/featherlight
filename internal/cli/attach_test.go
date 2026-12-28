package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaysmith202087/featherlight/internal/attach"
	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// blocks returns the text blocks of the newest message in request i.
func blocks(t *testing.T, s *setupEnv, i int) []string {
	t.Helper()
	msgs := s.api.body(t, i)["messages"].([]interface{})
	var got []string
	for _, b := range msgs[len(msgs)-1].(map[string]interface{})["content"].([]interface{}) {
		got = append(got, b.(map[string]interface{})["text"].(string))
	}
	return got
}

func equalBlocks(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n---\n") != strings.Join(want, "\n---\n") {
		t.Errorf("blocks sent:\n%q\nwant:\n%q", got, want)
	}
}

func textFile(t *testing.T, name, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func wrapped(name, text string) string {
	return "<attached_file name=\"" + name + "\">\n" + text + "\n</attached_file>"
}

func TestAttachGoesWithNextMessageOnly(t *testing.T) {
	s := newAskEnv(t)
	p := textFile(t, "error log.txt", "line 1\r\nline 2\r\n")
	code, out, errOut := s.chat(false, "/attach "+p+"\n/attach\nWhat is wrong?\nThanks\n/save Trip\n/export Trip\n")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"Attached error log.txt, 2 lines, 14 B (about ",
		"tokens, <$0.0001).",
		"It goes with your next message",
		"  1  error log.txt, 2 lines, 14 B\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	equalBlocks(t, blocks(t, s, 0), wrapped("error log.txt", "line 1\nline 2"), "What is wrong?")
	equalBlocks(t, blocks(t, s, 1), "Thanks")
	// The folder is private: only the name is sent.
	if strings.Contains(string(s.api.bodies[0]), filepath.Base(filepath.Dir(p))+"/") {
		t.Error("the file's folder was sent")
	}
	// The file stays part of the conversation.
	first := s.api.body(t, 1)["messages"].([]interface{})[0].(map[string]interface{})["content"].([]interface{})
	if len(first) != 2 {
		t.Errorf("first message resent with %d blocks, want 2", len(first))
	}

	// Saved, titled from the question, and opened again.
	ch, err := chats.Load(filepath.Join(s.chatsDir(), "Trip.json"))
	if err != nil {
		t.Fatal(err)
	}
	if ch.Title != "What is wrong?" || len(ch.Messages[0].Content) != 2 {
		t.Errorf("saved title %q, %d blocks", ch.Title, len(ch.Messages[0].Content))
	}
	md, err := os.ReadFile(filepath.Join(s.chatsDir(), "Trip.md"))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(md); !strings.Contains(text, "*Attached: error log.txt (2 lines)*") || strings.Contains(text, "line 1") {
		t.Errorf("export:\n%s", md)
	}
}

func TestLoadShowsAttachedNames(t *testing.T) {
	s := newAskEnv(t)
	p := textFile(t, "a.txt", "secret plans")
	s.chat(false, "/attach "+p+"\nHi\n/save x\n")
	_, out, _ := s.chat(false, "/load x\n")
	if !strings.Contains(out, "[attached: a.txt, 1 line, 12 B]\nYou: Hi\n") || strings.Contains(out, "secret plans") {
		t.Errorf("last exchange:\n%s", out)
	}
}

func TestAttachRefusals(t *testing.T) {
	s := newAskEnv(t)
	bin := textFile(t, "a.zip", "PK\x00\x01")
	big := textFile(t, "big.txt", strings.Repeat("x", attach.MaxFile+1))
	code, _, errOut := s.chat(false, strings.Join([]string{
		"/attach " + bin, "/attach " + big, "/attach " + filepath.Join(filepath.Dir(bin), "none.txt"),
		"/attach " + filepath.Dir(bin), "/detach", "/detach x", "Hi", "",
	}, "\n"))
	if code != ExitOK {
		t.Fatal(code)
	}
	for _, want := range []string{"binary file", "too large to attach", "not found", "is a folder"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	equalBlocks(t, blocks(t, s, 0), "Hi")
}

func TestAttachNeverSendsTheKeyFile(t *testing.T) {
	s := newAskEnv(t)
	store, err := config.Open(func(k string) string { return s.env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.KeyPath()); err != nil {
		if _, err := store.SaveKey("sk-ant-api03-" + strings.Repeat("x", 95)); err != nil {
			t.Fatal(err)
		}
	}
	other := textFile(t, "env.txt", "KEY=sk-ant-something\n")
	_, out, errOut := s.chat(false, "/attach "+store.KeyPath()+"\n/attach "+other+"\n/detach\nHi\n")
	if !strings.Contains(errOut, "file with your API key") {
		t.Errorf("stderr: %q", errOut)
	}
	if !strings.Contains(out, "Careful: this file seems to contain an Anthropic API key") {
		t.Errorf("no warning about a key in another file:\n%s", out)
	}
	equalBlocks(t, blocks(t, s, 0), "Hi")
}

func TestAttachLimits(t *testing.T) {
	s := newAskEnv(t)
	var in strings.Builder
	for i := 0; i < attach.MaxFiles+1; i++ {
		in.WriteString("/attach " + textFile(t, "f.txt", "x") + "\n")
	}
	_, _, errOut := s.chat(false, in.String())
	if !strings.Contains(errOut, "at most 10 files") {
		t.Errorf("count limit: %q", errOut)
	}

	big := strings.Repeat("x", attach.MaxFile)
	a, b, c := textFile(t, "a.txt", big), textFile(t, "b.txt", big), textFile(t, "c.txt", big)
	_, out, errOut := s.chat(false, "/attach "+a+"\n/attach "+b+"\n/attach "+a+"\n/attach "+c+"\n/detach 1\n/detach A.TXT\n/detach zzz\n/detach\n")
	if strings.Count(errOut, "doesn't fit") != 1 || !strings.Contains(errOut, "c.txt doesn't fit") {
		t.Errorf("total limit: %q", errOut)
	}
	if !strings.Contains(out, "Attached again: a.txt") {
		t.Errorf("attaching the same file twice:\n%s", out)
	}
	if !strings.Contains(out, "32,000-token budget") || !strings.Contains(out, "/context off") {
		t.Errorf("no warning that the file is over the budget:\n%s", out)
	}
	if !strings.Contains(out, "Removed b.txt.") || !strings.Contains(out, "Removed a.txt.") || !strings.Contains(out, "Nothing is attached.") {
		t.Errorf("detach:\n%s", out)
	}
}

// Failed messages keep their files, so sending again works.
func TestAttachSurvivesFailure(t *testing.T) {
	s := newAskEnv(t)
	s.api.failMessages = 1
	p := textFile(t, "a.txt", "data")
	_, out, errOut := s.chat(true, "/attach "+p+"\rWhat?\r"+keyUp+"\r"+keyCtrlD)
	if !strings.Contains(errOut, "(1 file is still attached.)") {
		t.Errorf("stderr: %q", errOut)
	}
	if !strings.Contains(out, "You [1 file]: ") {
		t.Errorf("prompt doesn't show the file:\n%s", out)
	}
	equalBlocks(t, blocks(t, s, 1), wrapped("a.txt", "data"), "What?")
}

func TestNewKeepsAttachedAndSaysSo(t *testing.T) {
	s := newAskEnv(t)
	p := textFile(t, "a.txt", "data")
	_, out, _ := s.chat(false, "/attach "+p+"\n/new\nHi\n")
	if !strings.Contains(out, "Still attached: 1 file") {
		t.Errorf("output:\n%s", out)
	}
	equalBlocks(t, blocks(t, s, 0), wrapped("a.txt", "data"), "Hi")
}

func TestAttachPath(t *testing.T) {
	dir := t.TempDir()
	odd := filepath.Join(dir, `odd\ name.txt`)
	if os.WriteFile(odd, []byte("x"), 0o600) != nil {
		odd = "" // not possible on this system
	}
	cases := []struct {
		arg     string
		windows bool
		want    string
	}{
		{"notes.txt", false, "notes.txt"},
		{"  my notes.txt ", false, "my notes.txt"},
		{`"/a/my notes.txt"`, false, "/a/my notes.txt"},
		{`'/a/my notes.txt'`, false, "/a/my notes.txt"},
		{`/a/my\ notes\ \(1\).txt`, false, "/a/my notes (1).txt"},
		{"~/n.txt", false, filepath.Join("/home/me", "n.txt")},
		{`C:\Users\me\n.txt`, true, `C:\Users\me\n.txt`},
		{`"C:\My Docs\n.txt"`, true, `C:\My Docs\n.txt`},
		{odd, false, odd}, // a file really called that wins
	}
	for _, c := range cases {
		if got := attachPath(c.arg, "/home/me", c.windows); got != c.want {
			t.Errorf("attachPath(%q) = %q, want %q", c.arg, got, c.want)
		}
	}
}

func TestPasteCommand(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"lines", "/paste\n  one\n\n\ttwo\n/end\n", "  one\n\n\ttwo"},
		{"with a question", "/paste Explain this:\nboom\n/END \n", "Explain this:\n\nboom"},
		{"commands inside are text", "/paste\n/quit\n//x\n/end\n", "/quit\n//x"},
		{"end of input sends", "/paste\nlast\n", "last"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newAskEnv(t)
			if code, _, errOut := s.chat(false, c.in); code != ExitOK || errOut != "" {
				t.Fatalf("code %d, %q", code, errOut)
			}
			if n := s.api.messageCount(); n != 1 {
				t.Fatalf("%d requests, want 1", n)
			}
			equalBlocks(t, blocks(t, s, 0), c.want)
		})
	}
}

func TestPasteCommandCanceledOrEmpty(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(false, "/paste\none\n/cancel\n/paste\n\n/end\n/retry\n")
	if s.api.messageCount() != 0 || !strings.Contains(out, "Canceled.") || !strings.Contains(out, "There was no text") ||
		!strings.Contains(out, "no failed message") {
		t.Errorf("%d requests, output:\n%s", s.api.messageCount(), out)
	}
	_, out, _ = s.chat(true, "/paste\rone\r"+keyCtrlC+keyCtrlC+"Hi\r"+keyCtrlD)
	if !strings.Contains(out, "Canceled.") || strings.Contains(out, "Type or paste") {
		t.Errorf("Ctrl-C:\n%s", out)
	}
}

func TestPasteCommandTooLong(t *testing.T) {
	s := newAskEnv(t)
	line := strings.Repeat("x", 1000) + "\n"
	_, _, errOut := s.chat(false, "/paste\n"+strings.Repeat(line, MaxChatLine/1000+2)+"/end\nHi\n")
	if !strings.Contains(errOut, "nothing was sent") {
		t.Errorf("stderr: %q", errOut)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Fatalf("%d requests, want only the next message", n)
	}
	equalBlocks(t, blocks(t, s, 0), "Hi")
}

func TestBracketedPasteIsOneMessage(t *testing.T) {
	s := newAskEnv(t)
	_, _, errOut := s.chat(true, "Why? \x1b[200~/save x\r\tb\x1b[201~\r"+
		"\x1b[200~/new\rtext\x1b[201~\r"+ // several lines are never a command
		"/paste\r\x1b[200~c\rd\r/end\r\x1b[201~\r"+keyCtrlD)
	if n := s.api.messageCount(); n != 3 {
		t.Fatalf("%d requests, want 3 (stderr %q)", n, errOut)
	}
	equalBlocks(t, blocks(t, s, 0), "Why? /save x\n\tb")
	equalBlocks(t, blocks(t, s, 1), "/new\ntext")
	equalBlocks(t, blocks(t, s, 2), "c\nd")
}

func TestOverlongPasteIsHeld(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(true, "\x1b[200~"+strings.Repeat("x", 256<<10+5)+"\x1b[201~\r"+keyCtrlD)
	if s.api.messageCount() != 0 || !strings.Contains(out, "the last 5 characters were left out") {
		t.Errorf("%d requests; output ends %q", s.api.messageCount(), out[len(out)-300:])
	}
}

func TestRetry(t *testing.T) {
	s := newAskEnv(t)
	s.api.failMessages = 1
	_, _, _ = s.chat(false, "/paste\na\nb\n/end\n/retry\n/retry\n")
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	equalBlocks(t, blocks(t, s, 1), "a\nb")
}

func TestHowToResendWithoutLineEditor(t *testing.T) {
	c := &chat{in: &chatInput{interactive: true}} // as on Windows
	if s := c.howToResend("a\nb"); !strings.Contains(s, "/retry") {
		t.Error(s)
	}
	if s := c.howToResend("a"); !strings.Contains(s, "Press Up") {
		t.Error(s)
	}
	if s := c.howToGetBack("a\nb"); !strings.Contains(s, "/retry") {
		t.Error(s)
	}
}
