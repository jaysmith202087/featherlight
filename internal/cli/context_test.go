package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// cacheMarks returns, for request i, which messages carry a cache_control
// breakpoint (by index).
func cacheMarks(t *testing.T, s *setupEnv, i int) []int {
	t.Helper()
	var marks []int
	msgs, _ := s.api.body(t, i)["messages"].([]interface{})
	for j, m := range msgs {
		for _, c := range m.(map[string]interface{})["content"].([]interface{}) {
			cc, ok := c.(map[string]interface{})["cache_control"]
			if !ok {
				continue
			}
			if cc.(map[string]interface{})["type"] != "ephemeral" {
				t.Errorf("request %d message %d: cache_control = %v", i, j, cc)
			}
			marks = append(marks, j)
		}
	}
	return marks
}

func (s *setupEnv) setConfig(t *testing.T, change func(*config.Config)) {
	t.Helper()
	st := s.store(t)
	cfg, _ := st.Load()
	change(&cfg)
	if err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestChatCachesNewestMessage(t *testing.T) {
	s := newAskEnv(t)
	code, _, errOut := s.chat(false, "Hi\nAnd again\n/save Cached\n", "chat")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if got := cacheMarks(t, s, 0); len(got) != 1 || got[0] != 0 {
		t.Errorf("first request breakpoints at %v, want [0]", got)
	}
	if got := cacheMarks(t, s, 1); len(got) != 1 || got[0] != 2 {
		t.Errorf("second request breakpoints at %v, want [2] (only the newest message)", got)
	}
	// The breakpoint is only in what's sent, never in the saved chat.
	b, err := os.ReadFile(filepath.Join(s.chatsDir(), "Cached.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "cache_control") {
		t.Errorf("saved chat holds cache_control:\n%s", b)
	}
}

func TestChatCacheOff(t *testing.T) {
	s := newAskEnv(t)
	if code, out, errOut := s.run("", "--cache", "off"); code != ExitOK || !strings.Contains(out, "Prompt caching is off") {
		t.Fatalf("setup --cache off: %d %q %q", code, out, errOut)
	}
	s.chat(false, "Hi\nAgain\n", "chat")
	for i := 0; i < 2; i++ {
		if got := cacheMarks(t, s, i); len(got) != 0 {
			t.Errorf("request %d has breakpoints %v with caching off", i, got)
		}
	}
	if code, out, _ := s.run("", "--cache", "on"); code != ExitOK || !strings.Contains(out, "Prompt caching is on") {
		t.Fatalf("setup --cache on: %q", out)
	}
	if code, _, errOut := s.run("", "--cache", "maybe"); code != ExitUsage || !strings.Contains(errOut, "on or off") {
		t.Errorf("--cache maybe: %d %q", code, errOut)
	}
}

func TestAskDoesNotCache(t *testing.T) {
	s := newAskEnv(t)
	if code, _, errOut := s.ask("", "Hello"); code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if got := cacheMarks(t, s, 0); len(got) != 0 {
		t.Errorf("ask sent breakpoints %v (a single question gains nothing from caching)", got)
	}
}

func TestChatRetriesWithoutCacheWhenRefused(t *testing.T) {
	s := newAskEnv(t)
	s.api.refuseCache = true
	code, out, errOut := s.chat(false, "Hi\nAgain\n/context\n", "chat")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	// Request 0 refused, 1 = retry without caching, 2 = second message.
	if n := s.api.messageCount(); n != 3 {
		t.Fatalf("%d requests, want 3", n)
	}
	if got := cacheMarks(t, s, 1); len(got) != 0 {
		t.Errorf("retry still has breakpoints %v", got)
	}
	if got := cacheMarks(t, s, 2); len(got) != 0 {
		t.Errorf("caching not left off: %v", got)
	}
	equalTurns(t, turns(t, s, 2), "user: Hi", "assistant: "+okReply, "user: Again")
	if strings.Count(errOut, "turned down prompt caching") != 1 {
		t.Errorf("want one note about caching, stderr:\n%s", errOut)
	}
	if strings.Contains(errOut, "featherlight:") {
		t.Errorf("the refusal was shown as an error:\n%s", errOut)
	}
	if strings.Count(out, replyLabel+okReply) != 2 {
		t.Errorf("replies missing:\n%s", out)
	}
	if !strings.Contains(out, "off for this chat (the API turned it down)") {
		t.Errorf("/context doesn't explain caching is off:\n%s", out)
	}
}

func TestCacheRefusedOnlyForCacheErrors(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&api.APIError{StatusCode: 400, Type: "invalid_request_error", Message: "messages.0.content.0.text.cache_control: Extra inputs are not permitted"}, true},
		{&api.APIError{StatusCode: 400, Type: "invalid_request_error", Message: "Prompt caching is not supported for this model"}, true},
		{&api.APIError{StatusCode: 400, Type: "invalid_request_error", Message: "messages: roles must alternate"}, false},
		{&api.APIError{StatusCode: 529, Type: "overloaded_error", Message: "Overloaded (cache)"}, false},
		{errors.New("cache"), false},
		{nil, false},
	}
	for _, c := range cases {
		if got := cacheRefused(c.err); got != c.want {
			t.Errorf("cacheRefused(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

// longMessage is about 1,700 raw estimated tokens: under the 2,000 minimum
// budget alone. The fixtures report 12 prompt tokens, so after the first
// reply the estimator scales its guesses down to a quarter (its floor),
// and each such message then counts as about 430 tokens.
func longMessage(tag string) string {
	return tag + " " + strings.Repeat("abcdef ", 857)
}

func sentTags(t *testing.T, s *setupEnv, i int) []string {
	t.Helper()
	var tags []string
	for _, m := range turns(t, s, i) {
		if strings.HasPrefix(m, "user: ") {
			tags = append(tags, strings.Fields(strings.TrimPrefix(m, "user: "))[0])
		}
	}
	return tags
}

func TestChatTrimsOldTurnsAtBudget(t *testing.T) {
	s := newAskEnv(t)
	if code, out, errOut := s.run("", "--context", "2000"); code != ExitOK || !strings.Contains(out, "2,000 tokens") {
		t.Fatalf("setup --context: %d %q %q", code, out, errOut)
	}
	var in strings.Builder
	for _, tag := range []string{"M1", "M2", "M3", "M4", "M5", "M6", "M7"} {
		in.WriteString(longMessage(tag) + "\n")
	}
	in.WriteString("/context\n")
	code, out, errOut := s.chat(false, in.String(), "chat")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	want := [][]string{
		{"M1"},
		{"M1", "M2"},
		{"M1", "M2", "M3"},
		{"M1", "M2", "M3", "M4"},
		{"M3", "M4", "M5"}, // over 2,000: trimmed to 1,500 or less
		{"M3", "M4", "M5", "M6"},
		{"M5", "M6", "M7"},
	}
	for i, w := range want {
		got := sentTags(t, s, i)
		if strings.Join(got, " ") != strings.Join(w, " ") {
			t.Errorf("request %d sent %v, want %v", i+1, got, w)
		}
		// Every request starts with a user message and is cached at its end.
		if turns(t, s, i)[0][:5] != "user:" {
			t.Errorf("request %d doesn't start with a user message", i+1)
		}
		if marks := cacheMarks(t, s, i); len(marks) != 1 || marks[0] != len(turns(t, s, i))-1 {
			t.Errorf("request %d breakpoints %v", i+1, marks)
		}
	}
	if n := strings.Count(errOut, "over the 2,000-token budget"); n != 2 {
		t.Errorf("want 2 trim notes, got %d:\n%s", n, errOut)
	}
	if !strings.Contains(errOut, "the oldest 4 messages are no longer sent: Claude sees the newest 5") {
		t.Errorf("first trim note wrong:\n%s", errOut)
	}
	if !strings.Contains(out, "Conversation: 14 messages") || !strings.Contains(out, "Sent with your next message: the newest 6") ||
		!strings.Contains(out, "Budget: 2,000 tokens (your setting)") {
		t.Errorf("/context output:\n%s", out)
	}
}

func TestContextCommandChangesBudgetForChat(t *testing.T) {
	s := newAskEnv(t)
	s.setConfig(t, func(c *config.Config) { c.ContextBudget = 2000 })
	in := strings.Join([]string{
		longMessage("M1"), longMessage("M2"), longMessage("M3"), longMessage("M4"), longMessage("M5"),
		"/context off", longMessage("M6"),
		"/context 2k", longMessage("M7"),
		"/context",
		"/context 0", "/context 5", "/context lots",
	}, "\n") + "\n"
	code, out, errOut := s.chat(false, in, "chat")
	if code != ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if got := sentTags(t, s, 4); strings.Join(got, " ") != "M3 M4 M5" {
		t.Fatalf("request 5 sent %v", got)
	}
	// Off: everything again.
	if got := sentTags(t, s, 5); strings.Join(got, " ") != "M1 M2 M3 M4 M5 M6" {
		t.Errorf("with /context off, sent %v", got)
	}
	if !strings.Contains(out, "No budget for this chat") {
		t.Errorf("/context off reply:\n%s", out)
	}
	// Back on: trims from the start again.
	if got := sentTags(t, s, 6); len(got) == 0 || got[0] == "M1" || got[len(got)-1] != "M7" {
		t.Errorf("with /context 2k, sent %v", got)
	}
	if !strings.Contains(out, "Budget for this chat: 2,000 tokens") || !strings.Contains(out, "(this chat only)") {
		t.Errorf("/context 2k output:\n%s", out)
	}
	for _, want := range []string{"would send nothing", "between 2,000 and 1,000,000", `"lots" isn't a number`} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	// The setting itself didn't change.
	cfg, _ := s.store(t).Load()
	if cfg.ContextBudget != 2000 {
		t.Errorf("/context changed the saved setting to %d", cfg.ContextBudget)
	}
}

func TestChatHugeMessageIsSentAnyway(t *testing.T) {
	s := newAskEnv(t)
	s.setConfig(t, func(c *config.Config) { c.ContextBudget = 2000 })
	code, _, errOut := s.chat(false, strings.Repeat("big ", 3000)+"\n", "chat")
	if code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "over the 2,000-token budget on its own. Sending it anyway") {
		t.Errorf("no note about the huge message:\n%s", errOut)
	}
	if n := s.api.messageCount(); n != 1 {
		t.Errorf("%d requests", n)
	}
}

func TestNewAndLoadResetTrimming(t *testing.T) {
	s := newAskEnv(t)
	s.setConfig(t, func(c *config.Config) { c.ContextBudget = 2000 })
	in := strings.Join([]string{
		longMessage("M1"), longMessage("M2"), longMessage("M3"), longMessage("M4"), longMessage("M5"),
		"/save Long", "/new", "short",
	}, "\n") + "\n"
	if code, _, errOut := s.chat(false, in, "chat"); code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	equalTurns(t, turns(t, s, 5), "user: short")
	// A saved long chat keeps every message; resuming trims again.
	s2 := s
	code, _, errOut := s2.chat(false, longMessage("M6")+"\n", "chat", "--resume", "Long")
	if code != ExitOK {
		t.Fatalf("resume: %d %s", code, errOut)
	}
	got := sentTags(t, s, 6)
	if len(got) == 0 || got[0] == "M1" || got[len(got)-1] != "M6" {
		t.Errorf("resumed long chat sent %v", got)
	}
	if !strings.Contains(errOut, "no longer sent") {
		t.Errorf("no trim note on resume:\n%s", errOut)
	}
}

func TestCachedUsageShownAndSavingsCounted(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_cached.sse"
	code, out, errOut := s.chatWith("Hi\nAgain\n/context\n", func(e *Env) { e.forceEditor = true }, "chat")
	if code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	// 12 + 300 + 4,000 prompt tokens, 4,000 of them from the cache.
	if !strings.Contains(errOut, "(4,312 in (4,000 from cache), 21 out") {
		t.Errorf("cost line:\n%s", errOut)
	}
	// Haiku 4.5: reads save $0.90/M, writes cost $0.25/M extra.
	// Per reply: 4000*0.9 - 300*0.25 = 3525 micro-dollars; two replies.
	if !strings.Contains(out, "4,000 of 4,312 tokens read from the cache, 300 written") {
		t.Errorf("/context cache line:\n%s", out)
	}
	if !strings.Contains(out, "saved so far: about $0.007") {
		t.Errorf("/context savings:\n%s", out)
	}
}

func TestParseBudget(t *testing.T) {
	good := map[string]int{
		"20000": 20000, "20,000": 20000, "20k": 20000, "20K": 20000, "1.5k": 0, "2.5k": 2500,
		"default": 0, "off": -1, "OFF": -1, "none": -1, "all": -1, " 32000 tokens ": 32000,
		"20k tokens": 20000, "1000000": 1000000, "20_000": 20000,
	}
	for in, want := range good {
		got, err := parseBudget(in)
		if in == "1.5k" {
			if err == nil {
				t.Errorf("parseBudget(1.5k) = %d, want an error (under the minimum)", got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("parseBudget(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-5", "1999", "1000001", "lots", "2kk", "k"} {
		if n, err := parseBudget(in); err == nil {
			t.Errorf("parseBudget(%q) = %d, want an error", in, n)
		}
	}
}

func TestSetupContextAndShow(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.run("", "--show")
	if !strings.Contains(out, "Context budget:  32,000 tokens (Featherlight's default") || !strings.Contains(out, "Prompt caching:  on") {
		t.Errorf("--show defaults:\n%s", out)
	}
	if code, out, _ := s.run("", "--context", "off"); code != ExitOK || !strings.Contains(out, "Context budget is off") {
		t.Fatalf("--context off: %q", out)
	}
	cfg, _ := s.store(t).Load()
	if cfg.ContextBudget != -1 || cfg.Budget() != 0 {
		t.Errorf("off saved as %d", cfg.ContextBudget)
	}
	s.run("", "--cache", "off")
	_, out, _ = s.run("", "--show")
	if !strings.Contains(out, "Context budget:  off") || !strings.Contains(out, "Prompt caching:  off") {
		t.Errorf("--show after changes:\n%s", out)
	}
	s.run("", "--context", "50k")
	_, out, _ = s.run("", "--show")
	if !strings.Contains(out, "Context budget:  50,000 tokens (past it") {
		t.Errorf("--show with 50k:\n%s", out)
	}
	s.run("", "--context", "default")
	if cfg, _ := s.store(t).Load(); cfg.ContextBudget != 0 {
		t.Errorf("default saved as %d", cfg.ContextBudget)
	}
	if code, _, errOut := s.run("", "--context", "12"); code != ExitUsage || !strings.Contains(errOut, "between") {
		t.Errorf("--context 12: %d %q", code, errOut)
	}
	if code, _, errOut := s.run("", "--context", "off", "--cache", "on"); code != ExitUsage || !strings.Contains(errOut, "only one of") {
		t.Errorf("two modes: %d %q", code, errOut)
	}
}

func TestContextWithEmptyChat(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.chat(false, "/context\n", "chat")
	if code != ExitOK || !strings.Contains(out, "Nothing to send yet") || !strings.Contains(out, "32,000 tokens (Featherlight's default)") {
		t.Errorf("/context on an empty chat:\n%s", out)
	}
	if s.api.messageCount() != 0 {
		t.Error("/context sent a request")
	}
}
