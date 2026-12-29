package cli

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

// The reply text recorded in stream_ok.sse.
const okReply = "Hello! Old laptops still work — café ☕ and emoji 👋.\nSecond line."

// Key sequences typed at the line editor.
const (
	keyUp    = "\x1b[A"
	keyCtrlC = "\x03"
	keyCtrlD = "\x04"
)

// chat runs featherlight with args in s's environment, reading stdin as a
// pipe. editor=true drives the line editor instead, as on a terminal.
func (s *setupEnv) chat(editor bool, stdin string, args ...string) (int, string, string) {
	var out, errb strings.Builder
	code := RunEnv(Env{
		Args:   args,
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:      func(k string) string { return s.env[k] },
		NewClient:   s.api.client,
		Now:         func() time.Time { return testNow },
		forceEditor: editor,
	})
	return code, out.String(), errb.String()
}

// turns decodes the messages of request i as "role: text" strings.
func turns(t *testing.T, s *setupEnv, i int) []string {
	t.Helper()
	body := s.api.body(t, i)
	msgs, _ := body["messages"].([]interface{})
	var got []string
	for _, m := range msgs {
		mm := m.(map[string]interface{})
		c := mm["content"].([]interface{})[0].(map[string]interface{})
		got = append(got, mm["role"].(string)+": "+c["text"].(string))
	}
	return got
}

func equalTurns(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n---\n") != strings.Join(want, "\n---\n") {
		t.Errorf("messages sent:\n%q\nwant:\n%q", got, want)
	}
}

func TestChatRemembersEarlierTurns(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "Hi\nHow are you?\n", "chat")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	equalTurns(t, turns(t, s, 0), "user: Hi")
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: How are you?")
	want := replyLabel + okReply + "\n\n" + replyLabel + okReply + "\n\n"
	if out != want {
		t.Errorf("stdout = %q, want %q (no prompts or banner when input is piped)", out, want)
	}
	if errOut != "" {
		t.Errorf("stderr = %q", errOut)
	}
	body := s.api.lastBody(t)
	if body["stream"] != true || body["model"] != "claude-haiku-4-5-20251001" || body["max_tokens"] != float64(1024) {
		t.Errorf("request settings: stream=%v model=%v max_tokens=%v", body["stream"], body["model"], body["max_tokens"])
	}
	if _, ok := body["system"]; ok {
		t.Errorf("system sent without --system: %v", body["system"])
	}
}

func TestNoArgsStartsChat(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.chat(false, "Hello\n")
	if code != ExitOK || s.api.messageCount() != 1 || !strings.HasPrefix(out, replyLabel) {
		t.Fatalf("code %d, %d requests, stdout %q, stderr %q", code, s.api.messageCount(), out, errOut)
	}
}

func TestChatOptions(t *testing.T) {
	s := newAskEnv(t)
	code, _, errOut := s.chat(false, "Hola\n", "chat", "--system", "  Answer in Spanish ", "--model", "claude-sonnet-4-5", "--max-tokens", "300")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	body := s.api.lastBody(t)
	if body["system"] != "Answer in Spanish" || body["model"] != "claude-sonnet-4-5" || body["max_tokens"] != float64(300) {
		t.Errorf("system=%v model=%v max_tokens=%v", body["system"], body["model"], body["max_tokens"])
	}
}

func TestChatUsageErrors(t *testing.T) {
	s := newAskEnv(t)
	cases := [][]string{
		{"chat", "what", "is", "this"},
		{"chat", "--max-tokens", "-5"},
		{"chat", "--max-tokens", "9999999"},
		{"chat", "--nope"},
		{"chat", "--model", "no-such-thing-xyz"},
	}
	for _, args := range cases {
		code, _, errOut := s.chat(false, "Hi\n", args...)
		if code != ExitUsage {
			t.Errorf("%q: code %d, want %d (stderr %q)", args, code, ExitUsage, errOut)
		}
	}
	if s.api.messageCount() != 0 {
		t.Errorf("a usage error still sent %d requests", s.api.messageCount())
	}
	code, _, errOut := s.chat(false, "", "chat", "--help")
	if code != ExitOK || !strings.Contains(errOut, "/quit") {
		t.Errorf("--help: code %d, stderr %q", code, errOut)
	}
}

func TestChatNeedsKey(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.chat(false, "Hi\n")
	if code != ExitError || !strings.Contains(errOut, "featherlight setup") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
	if out != "" || s.api.callCount() != 0 {
		t.Errorf("stdout %q, %d calls", out, s.api.callCount())
	}
}

func TestChatSkipsBlankLinesAndBOM(t *testing.T) {
	s := newAskEnv(t)
	code, _, errOut := s.chat(false, "\uFEFFHi\r\n\n   \n\t\nAgain")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	equalTurns(t, turns(t, s, 1), "user: Hi", "assistant: "+okReply, "user: Again")
}

func TestChatSlashCommands(t *testing.T) {
	s := newAskEnv(t)
	in := "/help\n/HELP\n/frobnicate\n/etc/hosts is missing\n/quit\nnever sent\n"
	code, out, errOut := s.chat(false, in)
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if strings.Count(out, "leave (or press Ctrl-D") != 2 {
		t.Errorf("help not shown twice:\n%s", out)
	}
	if !strings.Contains(out, "Unknown command /frobnicate") {
		t.Errorf("unknown command not reported:\n%s", out)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Fatalf("%d requests, want 1 (the /etc/hosts line only)", n)
	}
	equalTurns(t, turns(t, s, 0), "user: /etc/hosts is missing")
	for _, q := range []string{"/exit", "/bye", "/q", "/Quit"} {
		s := newAskEnv(t)
		if code, _, _ := s.chat(false, q+"\nHi\n"); code != ExitOK || s.api.messageCount() != 0 {
			t.Errorf("%s didn't leave: code %d, %d requests", q, code, s.api.messageCount())
		}
	}
}

func TestParseSlash(t *testing.T) {
	type res struct {
		kind      int
		name, arg string
	}
	cases := map[string]res{
		"/quit":            {slashKnown, "quit", ""},
		"/Help":            {slashKnown, "help", ""},
		"/?":               {slashKnown, "help", ""},
		"/EXIT":            {slashKnown, "quit", ""},
		"/save Trip plans": {slashKnown, "save", "Trip plans"},
		"/save\t  x  ":     {slashKnown, "save", "x"},
		"/model sonnet":    {slashKnown, "model", "sonnet"},
		"/cls":             {slashKnown, "clear", ""},
		"/usage":           {slashKnown, "cost", ""},
		"/open 2":          {slashKnown, "load", "2"},
		"/frobnicate":      {slashUnknown, "frobnicate", ""},
		"/Mdoel":           {slashUnknown, "mdoel", ""},
		"/":                {slashMessage, "", "/"},
		"/ 2":              {slashMessage, "", "/ 2"},
		"/etc/hosts":       {slashMessage, "", "/etc/hosts"},
		"/etc is missing":  {slashMessage, "", "/etc is missing"},
		"/über":            {slashMessage, "", "/über"},
		"/2":               {slashMessage, "", "/2"},
		"//help":           {slashMessage, "", "/help"},
		"// x":             {slashMessage, "", "/ x"},
		"hi /quit":         {slashMessage, "", "hi /quit"},
	}
	for in, want := range cases {
		k, n, a := parseSlash(in)
		if (res{k, n, a}) != want {
			t.Errorf("parseSlash(%q) = %v %q %q; want %v", in, k, n, a, want)
		}
	}
	if got := suggestSlash("mdoel"); got != "model" {
		t.Errorf("suggestSlash(mdoel) = %q", got)
	}
	if got := suggestSlash("xyzzy"); got != "" {
		t.Errorf("suggestSlash(xyzzy) = %q", got)
	}
}

func TestChatFailedTurnIsDropped(t *testing.T) {
	s := newAskEnv(t)
	s.api.failMessages = 1
	code, out, errOut := s.chat(false, "First try\nSecond\n")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	// The failed exchange isn't part of the conversation any more.
	equalTurns(t, turns(t, s, 1), "user: Second")
	if !strings.Contains(strings.ToLower(errOut), "overloaded") {
		t.Errorf("error not explained: %q", errOut)
	}
	if strings.Contains(errOut, "Press Up") {
		t.Errorf("piped chat mentions the Up key: %q", errOut)
	}
	if !strings.HasPrefix(out, replyLabel+"\n\n") {
		t.Errorf("stdout %q; want the empty label line closed", out)
	}
}

func TestChatCutStreamIsDropped(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_cut.sse"
	code, _, errOut := s.chat(false, "One\nTwo\n")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(errOut, "incomplete and won't be part of the conversation") {
		t.Errorf("stderr %q", errOut)
	}
	equalTurns(t, turns(t, s, 1), "user: Two")
}

func TestChatKeepsTruncatedReply(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_max_tokens.sse"
	code, _, errOut := s.chat(false, "One\nTwo\n")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(errOut, "length limit") {
		t.Errorf("stop note missing: %q", errOut)
	}
	got := turns(t, s, 1)
	if len(got) != 3 || !strings.HasPrefix(got[1], "assistant: ") || got[1] == "assistant: " {
		t.Errorf("cut-off reply not kept: %q", got)
	}
}

func TestChatEditorSession(t *testing.T) {
	s := newAskEnv(t)
	// Type a message, recall it with Up and send it again, then leave
	// with Ctrl-C on an empty line.
	in := "Hi there\r" + keyUp + "\r" + keyCtrlC
	code, out, errOut := s.chat(true, in)
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if n := s.api.messageCount(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	equalTurns(t, turns(t, s, 1), "user: Hi there", "assistant: "+okReply, "user: Hi there")
	for _, want := range []string{"Featherlight chat with claude-haiku-4-5-20251001", chatPrompt, "Bye!"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestChatEditorCtrlCClearsLine(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.chat(true, "half-typed"+keyCtrlC+"real\r"+keyCtrlD)
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
	equalTurns(t, turns(t, s, 0), "user: real")
	if !strings.HasSuffix(out, "Bye!\n") {
		t.Errorf("output doesn't end with Bye!: %q", out[len(out)-20:])
	}
}

func TestChatEditorRetryAfterError(t *testing.T) {
	s := newAskEnv(t)
	s.api.failMessages = 1
	code, _, errOut := s.chat(true, "Lost message\r"+keyUp+"\r"+keyCtrlD)
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(errOut, "Press Up") {
		t.Errorf("no hint to press Up: %q", errOut)
	}
	equalTurns(t, turns(t, s, 1), "user: Lost message")
}

func TestChatEditorHelpListsKeys(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.chat(true, "/help\r"+keyCtrlD)
	if !strings.Contains(out, "Ctrl-W") || !strings.Contains(out, "Up/Down") {
		t.Errorf("editor help missing keys:\n%s", out)
	}
}

func TestReadLimitedLine(t *testing.T) {
	long := strings.Repeat("x", 10000)
	r := bufio.NewReaderSize(strings.NewReader(long+"\nnext\n"), 16)
	got, cut, err := readLimitedLine(r, 100)
	if err != nil || got != strings.Repeat("x", 100) || cut != 9900 {
		t.Errorf("got %d bytes, %d cut, %v", len(got), cut, err)
	}
	got, cut, err = readLimitedLine(r, 100)
	if err != nil || got != "next\n" || cut != 0 {
		t.Errorf("next line = %q, %d cut, %v", got, cut, err)
	}
	// A line that only just fits lost nothing but its line end.
	r = bufio.NewReader(strings.NewReader("12345\n"))
	if got, cut, err = readLimitedLine(r, 5); err != nil || got != "12345" || cut != 0 {
		t.Errorf("line at the limit = %q, %d cut, %v", got, cut, err)
	}
}
