package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const askKey = "sk-ant-api03-ASKTESTKEY000000000000000000000000000000000000"

// ask runs "featherlight ask <args>" in s's environment with stdin as input.
func (s *setupEnv) ask(stdin string, args ...string) (int, string, string) {
	return s.askCtx(nil, stdin, args...)
}

func (s *setupEnv) askCtx(ctx context.Context, stdin string, args ...string) (int, string, string) {
	var out, errb strings.Builder
	code := RunEnv(Env{
		Args:   append([]string{"ask"}, args...),
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:    func(k string) string { return s.env[k] },
		NewClient: s.api.client,
		Now:       func() time.Time { return testNow },
		Ctx:       ctx,
	})
	return code, out.String(), errb.String()
}

func newAskEnv(t *testing.T) *setupEnv {
	t.Helper()
	s := newSetupEnv(t)
	s.withKey(t, askKey)
	return s
}

func firstUserText(t *testing.T, body map[string]interface{}) string {
	t.Helper()
	msgs, _ := body["messages"].([]interface{})
	if len(msgs) != 1 {
		t.Fatalf("want 1 message, got %d: %v", len(msgs), body["messages"])
	}
	m := msgs[0].(map[string]interface{})
	if m["role"] != "user" {
		t.Fatalf("role = %v", m["role"])
	}
	c := m["content"].([]interface{})[0].(map[string]interface{})
	return c["text"].(string)
}

func TestAskStreamsReply(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.ask("", "Hello", "there")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	want := "Hello! Old laptops still work — café ☕ and emoji 👋.\nSecond line.\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if errOut != "" {
		t.Errorf("unexpected stderr %q", errOut)
	}
	body := s.api.lastBody(t)
	if got := firstUserText(t, body); got != "Hello there" {
		t.Errorf("question sent = %q", got)
	}
	if body["stream"] != true {
		t.Errorf("stream = %v", body["stream"])
	}
	// No model chosen: the newest Haiku from the (fetched) list.
	if body["model"] != "claude-haiku-4-5-20251001" {
		t.Errorf("model = %v", body["model"])
	}
	if body["max_tokens"] != float64(1024) {
		t.Errorf("max_tokens = %v", body["max_tokens"])
	}
	if _, ok := body["system"]; ok {
		t.Errorf("system sent without --system: %v", body["system"])
	}
	if strings.Contains(out+errOut, askKey) {
		t.Error("API key printed")
	}
}

func TestAskUsesSavedModelWithoutListCall(t *testing.T) {
	s := newAskEnv(t)
	if code, _, e := s.models("", "use", "sonnet"); code != ExitOK {
		t.Fatalf("models use: %s", e)
	}
	before := s.api.callCount()
	code, _, errOut := s.ask("", "hi")
	if code != ExitOK {
		t.Fatal(errOut)
	}
	if got := s.api.lastBody(t)["model"]; got != "claude-sonnet-4-5-20250929" {
		t.Errorf("model = %v", got)
	}
	if n := s.api.callCount() - before; n != 1 {
		t.Errorf("%d requests, want just the message", n)
	}
}

func TestAskFlags(t *testing.T) {
	s := newAskEnv(t)
	// Flags after the words work too.
	code, _, errOut := s.ask("", "what", "--model", "opus", "is", "--max-tokens", "300", "--system", " Be brief. ", "this")
	if code != ExitOK {
		t.Fatal(errOut)
	}
	body := s.api.lastBody(t)
	if body["model"] != "claude-opus-4-5-20251101" {
		t.Errorf("model = %v", body["model"])
	}
	if body["max_tokens"] != float64(300) {
		t.Errorf("max_tokens = %v", body["max_tokens"])
	}
	if body["system"] != "Be brief." {
		t.Errorf("system = %q", body["system"])
	}
	if got := firstUserText(t, body); got != "what is this" {
		t.Errorf("question = %q", got)
	}
}

func TestAskFullModelIDSkipsLookup(t *testing.T) {
	s := newAskEnv(t)
	before := s.api.callCount()
	if code, _, e := s.ask("", "--model", "claude-future-9-9", "hi"); code != ExitOK {
		t.Fatal(e)
	}
	if got := s.api.lastBody(t)["model"]; got != "claude-future-9-9" {
		t.Errorf("model = %v", got)
	}
	if n := s.api.callCount() - before; n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestAskUnknownModel(t *testing.T) {
	s := newAskEnv(t)
	code, _, errOut := s.ask("", "--model", "gpt", "hi")
	if code != ExitUsage {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(errOut, `no model matches "gpt"`) || !strings.Contains(errOut, "featherlight models") {
		t.Errorf("stderr %q", errOut)
	}
	if s.api.messageCount() != 0 {
		t.Error("message sent despite bad model")
	}
}

func TestAskDashAfterDoubleDash(t *testing.T) {
	s := newAskEnv(t)
	if code, _, e := s.ask("", "--", "-v", "means", "verbose?"); code != ExitOK {
		t.Fatal(e)
	}
	if got := firstUserText(t, s.api.lastBody(t)); got != "-v means verbose?" {
		t.Errorf("question = %q", got)
	}
}

func TestAskPipedInput(t *testing.T) {
	tests := []struct {
		name  string
		stdin string
		args  []string
		want  string
	}{
		{"no words reads stdin", "  What is RAM?\n", nil, "What is RAM?"},
		{"dash reads stdin", "\uFEFFline one\r\nline two\n", []string{"-"}, "line one\r\nline two"},
		{"question then text", "panic: nil map\n", []string{"Explain", "this:", "-"}, "Explain this:\n\npanic: nil map"},
		{"empty pipe with words", "", []string{"hi", "-"}, "hi"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newAskEnv(t)
			if code, _, e := s.ask(tc.stdin, tc.args...); code != ExitOK {
				t.Fatal(e)
			}
			if got := firstUserText(t, s.api.lastBody(t)); got != tc.want {
				t.Errorf("question = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAskInputProblems(t *testing.T) {
	tests := []struct {
		name  string
		stdin string
		args  []string
		code  int
		msg   string
	}{
		{"empty", "  \n", nil, ExitUsage, "question is empty"},
		{"too large", strings.Repeat("a", MaxAskInput+1), []string{"-"}, ExitError, "larger than 1024 KB"},
		{"not text", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", []string{"-"}, ExitError, "isn't text"},
		{"bad max tokens", "", []string{"--max-tokens", "-5", "hi"}, ExitUsage, "--max-tokens"},
		{"huge max tokens", "", []string{"--max-tokens", "9999999", "hi"}, ExitUsage, "--max-tokens"},
		{"unknown flag", "", []string{"--colour", "hi"}, ExitUsage, "flag provided but not defined"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newAskEnv(t)
			code, _, errOut := s.ask(tc.stdin, tc.args...)
			if code != tc.code || !strings.Contains(errOut, tc.msg) {
				t.Errorf("code %d stderr %q; want %d and %q", code, errOut, tc.code, tc.msg)
			}
			if s.api.messageCount() != 0 {
				t.Error("message sent")
			}
		})
	}
}

func TestAskMaxTokensBoundary(t *testing.T) {
	s := newAskEnv(t)
	if code, _, e := s.ask("", "--max-tokens", "128000", "hi"); code != ExitOK {
		t.Fatal(e)
	}
	if got := s.api.lastBody(t)["max_tokens"]; got != float64(128000) {
		t.Errorf("max_tokens = %v", got)
	}
}

func TestAskHelp(t *testing.T) {
	s := newSetupEnv(t)
	code, _, errOut := s.ask("", "--help")
	if code != ExitOK || !strings.Contains(errOut, "featherlight ask [options] <question>") || !strings.Contains(errOut, "-no-stream") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
}

func TestAskNoKey(t *testing.T) {
	s := newSetupEnv(t)
	code, _, errOut := s.ask("", "hi")
	if code != ExitError || !strings.Contains(errOut, "featherlight setup") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
	if s.api.callCount() != 0 {
		t.Error("went online without a key")
	}
}

func TestAskEnvKeyOverrides(t *testing.T) {
	s := newSetupEnv(t)
	s.env["ANTHROPIC_API_KEY"] = "sk-ant-api03-FROMENV0000000000000000000000000000000000000"
	if code, _, e := s.ask("", "hi"); code != ExitOK {
		t.Fatal(e)
	}
	s.api.mu.Lock()
	last := s.api.keys[len(s.api.keys)-1]
	s.api.mu.Unlock()
	if last != s.env["ANTHROPIC_API_KEY"] {
		t.Errorf("sent key %q", last)
	}
}

func TestAskNoStream(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.ask("", "--no-stream", "--usage", "hi")
	if code != ExitOK {
		t.Fatal(errOut)
	}
	if out != "Hello! Old laptops still have plenty of life in them.\n" {
		t.Errorf("stdout %q", out)
	}
	if _, ok := s.api.lastBody(t)["stream"]; ok {
		t.Error("stream flag sent with --no-stream")
	}
	if !strings.Contains(errOut, "Model: claude-haiku-4-5-20251001. Tokens: 14 in, 15 out.") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestAskUsageStreamed(t *testing.T) {
	s := newAskEnv(t)
	_, _, errOut := s.ask("", "--usage", "hi")
	if !strings.Contains(errOut, "Tokens: 12 in, 21 out.") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestAskMaxTokensNote(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_max_tokens.sse"
	code, out, errOut := s.ask("", "--max-tokens", "8", "tell me a story")
	if code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if out == "" || !strings.HasSuffix(out, "\n") {
		t.Errorf("stdout %q", out)
	}
	if !strings.Contains(errOut, "length limit") || !strings.Contains(errOut, "larger --max-tokens (this time: 8)") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestAskStreamErrors(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		partial bool
		msg     string
	}{
		{"overloaded mid-stream", "stream_error_overloaded.sse", true, "overloaded"},
		{"connection dropped", "stream_cut.sse", true, "incomplete"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newAskEnv(t)
			s.api.stream = tc.fixture
			code, out, errOut := s.ask("", "hi")
			if code != ExitError {
				t.Fatalf("code %d", code)
			}
			if tc.partial && (out == "" || !strings.HasSuffix(out, "\n")) {
				t.Errorf("partial reply not printed on its own line: %q", out)
			}
			if !strings.Contains(errOut, tc.msg) || !strings.Contains(errOut, "incomplete") {
				t.Errorf("stderr %q", errOut)
			}
		})
	}
}

func TestAskAPIErrors(t *testing.T) {
	tests := []struct {
		status int
		msgs   []string
	}{
		{http.StatusNotFound, []string{"model", "featherlight models --refresh", "Model used: claude-gone-1"}},
		{529, []string{"overloaded"}},
		{http.StatusTooManyRequests, []string{"rate limit"}},
	}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			s := newAskEnv(t)
			s.api.status = tc.status
			code, out, errOut := s.ask("", "--model", "claude-gone-1", "hi")
			if code != ExitError || out != "" {
				t.Fatalf("code %d stdout %q", code, out)
			}
			for _, m := range tc.msgs {
				if !strings.Contains(errOut, m) {
					t.Errorf("stderr %q lacks %q", errOut, m)
				}
			}
			if strings.Contains(errOut, "incomplete") {
				t.Error("claimed a partial reply")
			}
		})
	}
}

func TestAskRejectedKey(t *testing.T) {
	s := newSetupEnv(t)
	s.env["ANTHROPIC_API_KEY"] = "sk-ant-api03-REJECT00000000000000000000000000000000000000"
	code, _, errOut := s.ask("", "--model", "haiku", "hi")
	if code != ExitError || !strings.Contains(errOut, "not accepted") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
	if strings.Contains(errOut, s.env["ANTHROPIC_API_KEY"]) {
		t.Error("key printed")
	}
}

func TestAskOffline(t *testing.T) {
	s := newAskEnv(t)
	s.api.down = true
	code, _, errOut := s.ask("", "--model", "claude-haiku-4-5", "hi")
	if code != ExitError || !strings.Contains(strings.ToLower(errOut), "connect") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
}

func TestAskCtrlCStopsReply(t *testing.T) {
	s := newAskEnv(t)
	s.api.block = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		// Wait until the request is in flight, then "press Ctrl-C".
		for s.api.messageCount() == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	done := make(chan struct{})
	var code int
	var out, errOut string
	go func() {
		code, out, errOut = s.askCtx(ctx, "", "hi")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("ask didn't stop after cancel")
	}
	if code != ExitInterrupted {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
	if out != "Hello\n" {
		t.Errorf("stdout %q", out)
	}
	if !strings.Contains(errOut, "Stopped") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestParseInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	b := fs.Bool("b", false, "")
	words, err := parseInterspersed(fs, []string{"a", "-b", "c", "--", "-b", "--"})
	if err != nil || !*b || strings.Join(words, "|") != "a|c|-b|--" {
		t.Errorf("words %q b %v err %v", words, *b, err)
	}
	if _, err := parseInterspersed(fs, []string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("err %v", err)
	}
}

func TestLooksLikeModelID(t *testing.T) {
	for s, want := range map[string]bool{
		"claude-haiku-4-5":           true,
		"claude-3-5-sonnet-20241022": true,
		"claude-sonnet":              false,
		"sonnet-4-5":                 false,
		"claude-4 5":                 false,
		"claude-é-4":                 false,
	} {
		if got := looksLikeModelID(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

type failWriter struct{ n int }

func (f *failWriter) Write(p []byte) (int, error) {
	f.n++
	return 0, errors.New("broken pipe")
}

func TestLineEndWriter(t *testing.T) {
	var b strings.Builder
	w := &lineEndWriter{w: &b}
	w.finish()
	if b.String() != "" {
		t.Error("newline added to empty output")
	}
	io.WriteString(w, "a\n")
	w.finish()
	io.WriteString(w, "b")
	w.finish()
	if b.String() != "a\nb\n" {
		t.Errorf("%q", b.String())
	}
	fw := &failWriter{}
	w = &lineEndWriter{w: fw}
	io.WriteString(w, "x")
	io.WriteString(w, "y")
	w.finish()
	if fw.n != 1 {
		t.Errorf("kept writing after failure: %d writes", fw.n)
	}
}
