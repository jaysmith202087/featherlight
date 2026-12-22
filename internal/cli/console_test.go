package cli

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// runConsole runs featherlight with args, with stdout and stderr treated as
// the console c. editor=true types stdin at the line editor.
func (s *setupEnv) runConsole(c console, editor bool, stdin string, args ...string) (int, string, string) {
	var out, errb strings.Builder
	code := RunEnv(Env{
		Args:   args,
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:       func(k string) string { return s.env[k] },
		NewClient:    s.api.client,
		Now:          func() time.Time { return testNow },
		forceEditor:  editor,
		forceConsole: &c,
	})
	return code, out.String(), errb.String()
}

func TestChooseColor(t *testing.T) {
	cases := []struct {
		env     map[string]string
		setting string
		mode    string
		source  string
	}{
		{nil, "", colorAuto, "default"},
		{nil, "never", colorNever, "settings"},
		{nil, "Always", colorAlways, "settings"},
		{nil, "purple", colorAuto, "default"},
		{map[string]string{"NO_COLOR": "1"}, "always", colorNever, envNoColor},
		{map[string]string{"NO_COLOR": ""}, "", colorAuto, "default"},
		{map[string]string{"FEATHERLIGHT_COLOR": "always", "NO_COLOR": "1"}, "", colorAlways, envColor},
		{map[string]string{"FEATHERLIGHT_COLOR": "off"}, "always", colorNever, envColor},
		{map[string]string{"FEATHERLIGHT_COLOR": "bogus"}, "never", colorNever, "settings"},
	}
	for _, c := range cases {
		got := chooseColor(func(k string) string { return c.env[k] }, c.setting)
		if got.mode != c.mode || got.source != c.source {
			t.Errorf("env %v setting %q: got %+v, want %s from %s", c.env, c.setting, got, c.mode, c.source)
		}
	}
}

func TestTerminalColors(t *testing.T) {
	cases := []struct {
		goos   string
		env    map[string]string
		ansiOK bool
		want   bool
	}{
		{"linux", map[string]string{"TERM": "xterm-256color"}, true, true},
		{"linux", map[string]string{"TERM": "dumb"}, true, false},
		{"linux", nil, true, false}, // no TERM: probably not a real terminal
		{"darwin", map[string]string{"TERM": "xterm"}, true, true},
		{"windows", nil, true, true},   // Windows 10+: ANSI turned on
		{"windows", nil, false, false}, // Windows 7/8: plain
		{"windows", map[string]string{"ANSICON": "80x300 (80x25)"}, false, true},
		{"windows", map[string]string{"ConEmuANSI": "ON"}, false, true},
		{"windows", map[string]string{"TERM": "dumb"}, true, false},
	}
	for _, c := range cases {
		if got := terminalColors(func(k string) string { return c.env[k] }, c.goos, c.ansiOK); got != c.want {
			t.Errorf("%s %v ansiOK=%v: got %v", c.goos, c.env, c.ansiOK, got)
		}
	}
}

func TestOpenConsoleOnNonTerminal(t *testing.T) {
	env := Env{Getenv: func(string) string { return "" }}
	var b strings.Builder
	c, restore := openConsole(env, &b, colorChoice{mode: colorAuto})
	restore()
	if c.color || c.canShow != nil {
		t.Errorf("auto on a buffer: %+v", c)
	}
	c, _ = openConsole(env, &b, colorChoice{mode: colorAlways})
	if !c.color {
		t.Error("always should color even a pipe")
	}
	if got := (console{}).paint(sgrError, "x"); got != "x" {
		t.Errorf("paint without color = %q", got)
	}
	if got := (console{color: true}).paint(sgrError, "x"); got != "\x1b[31mx\x1b[0m" {
		t.Errorf("paint = %q", got)
	}
}

func TestFallbackTables(t *testing.T) {
	if len(latin1Upper) != 64 || len(latinExtA) != 128 {
		t.Fatalf("table sizes %d %d", len(latin1Upper), len(latinExtA))
	}
	for r := rune(0xC0); r <= 0x17F; r++ {
		s := fallbackText(r)
		if s == "" || s == "*" || s == "?" {
			t.Errorf("%q has no look-alike (%q)", r, s)
		}
		for _, c := range s {
			if c >= 0x80 {
				t.Errorf("%q -> %q isn't ASCII", r, s)
			}
		}
	}
	for _, s := range fallbackPunct {
		for _, c := range s {
			if c >= 0x80 {
				t.Errorf("look-alike %q isn't ASCII", s)
			}
		}
	}
	for in, want := range map[rune]string{
		'é': "e", 'Ç': "C", 'ß': "ss", 'Œ': "OE", 'ő': "o", 'Ł': "L", 'ž': "z", 'ÿ': "y",
		'—': "--", '–': "-", '“': `"`, '’': "'", '…': "...", '•': "*", '→': "->",
		'✅': "[v]", '\u00a0': " ", '\u200b': "", '\u0301': "", '\ufe0f': "",
		'👋': "", '☕': "?", 'Ж': "?", '日': "?",
	} {
		if got := fallbackText(in); got != want {
			t.Errorf("fallbackText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReplyUsesLookAlikes(t *testing.T) {
	// A console like Windows 7's raster font with code page 437 has "é"
	// but no dashes, curly quotes or emoji.
	cp437ish := func(r rune) bool { return r < 0x80 || r == 'é' }
	for _, width := range []int{0, 30} {
		var b strings.Builder
		w := newReplyWriter(&b, true, width, 0)
		w.canShow = cp437ish
		for _, piece := range []string{"Café — “quoted” … ", "naïve ", "👋 ok\n"} {
			w.WriteString(piece)
		}
		w.finish()
		got := b.String()
		want := "Café -- \"quoted\" ... naive  ok\n"
		if width == 30 {
			want = "Café -- \"quoted\" ... naive\nok\n"
		}
		if got != want {
			t.Errorf("width %d: got %q, want %q", width, got, want)
		}
	}
	// Pipes get the exact text whatever the console can draw.
	var b strings.Builder
	w := newReplyWriter(&b, false, 0, 0)
	w.canShow = cp437ish
	w.WriteString("— 👋")
	w.finish()
	if b.String() != "— 👋\n" {
		t.Errorf("pipe output changed: %q", b.String())
	}
}

func TestChatColors(t *testing.T) {
	s := newAskEnv(t)
	code, out, errOut := s.runConsole(console{color: true}, true, "Hi\r/quit\r", "chat")
	if code != ExitOK {
		t.Fatalf("code %d: %s", code, errOut)
	}
	for _, want := range []string{"\x1b[1;32mYou:\x1b[0m ", "\x1b[1;35mClaude:\x1b[0m Hello!"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%q", want, out)
		}
	}
	// Errors are red.
	s.api.failMessages = 1
	_, _, errOut = s.runConsole(console{color: true}, false, "Hi\n", "chat")
	if !strings.Contains(errOut, "\x1b[31mfeatherlight: ") {
		t.Errorf("error not red: %q", errOut)
	}
}

func TestChatWithoutColorHasNoEscapes(t *testing.T) {
	s := newAskEnv(t)
	s.api.failMessages = 1
	code, out, errOut := s.runConsole(console{}, false, "Hi\nAgain\n", "chat")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	if strings.Contains(out+errOut, "\x1b") {
		t.Errorf("escape codes without color:\n%q\n%q", out, errOut)
	}
}

func TestChatLookAlikesOnLimitedConsole(t *testing.T) {
	s := newAskEnv(t)
	ascii := func(r rune) bool { return r < 0x80 }
	_, out, _ := s.runConsole(console{canShow: ascii}, false, "Hi\n", "chat")
	// okReply: "Hello! Old laptops still work — café ☕ and emoji 👋."
	// Piped output isn't changed (it's not a terminal here), so force one.
	if !strings.Contains(out, okReply) {
		t.Errorf("piped reply changed: %q", out)
	}
	var o, e strings.Builder
	code := RunEnv(Env{
		Args: []string{"chat"}, Stdin: strings.NewReader("Hi\n"), Stdout: &o, Stderr: &e,
		Getenv: func(k string) string { return s.env[k] }, NewClient: s.api.client,
		Now: func() time.Time { return testNow }, forceTerminal: true,
		forceConsole: &console{canShow: ascii},
	})
	if code != ExitOK {
		t.Fatal(e.String())
	}
	if !strings.Contains(o.String(), "Old laptops still work -- cafe ? and emoji .") {
		t.Errorf("look-alikes not used: %q", o.String())
	}
}

func TestAskDecodesLegacyPipedText(t *testing.T) {
	cases := []struct {
		name, stdin, want, note string
	}{
		{"windows-1252", "caf\xe9 \x96 na\xefve\r\n", "café – naïve", "read as Windows-1252"},
		{"utf-16 from PowerShell", "\xff\xfeh\x00\xe9\x00\r\x00\n\x00", "hé", "read as UTF-16 (little-endian)"},
		{"utf-8 says nothing", "caf\xc3\xa9\n", "café", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newAskEnv(t)
			code, _, errOut := s.ask(c.stdin, "-")
			if code != ExitOK {
				t.Fatalf("code %d: %s", code, errOut)
			}
			if got := firstUserText(t, s.api.lastBody(t)); got != c.want {
				t.Errorf("question = %q, want %q", got, c.want)
			}
			if c.note == "" && strings.Contains(errOut, "isn't UTF-8") || !strings.Contains(errOut, c.note) {
				t.Errorf("stderr %q, want note %q", errOut, c.note)
			}
		})
	}
}

func TestChatDecodesPipedText(t *testing.T) {
	s := newAskEnv(t)
	// A UTF-16 file, as PowerShell 5's "Out-File" writes it.
	utf16 := "\xff\xfeH\x00i\x00 \x00\x3d\xd8\x4b\xdc\r\x00\n\x00"
	if code, _, e := s.chat(false, utf16, "chat"); code != ExitOK {
		t.Fatal(e)
	}
	equalTurns(t, turns(t, s, s.api.messageCount()-1), "user: Hi 👋")

	s = newAskEnv(t)
	code, _, errOut := s.chat(false, "caf\xe9\nna\xefve\n", "chat")
	if code != ExitOK {
		t.Fatal(errOut)
	}
	if n := strings.Count(errOut, "read as Windows-1252"); n != 1 {
		t.Errorf("encoding note shown %d times, want once: %q", n, errOut)
	}
	got := turns(t, s, s.api.messageCount()-1)
	if len(got) != 3 || got[0] != "user: café" || got[2] != "user: naïve" {
		t.Errorf("turns %q", got)
	}
	for _, g := range got {
		if !utf8.ValidString(g) {
			t.Errorf("invalid UTF-8 sent: %q", g)
		}
	}

	s = newAskEnv(t)
	_, _, errOut = s.chat(false, "a\x00b\n", "chat")
	if !strings.Contains(errOut, "isn't text") || s.api.messageCount() != 0 {
		t.Errorf("binary line: stderr %q, %d messages", errOut, s.api.messageCount())
	}
}

func TestSetupShowColors(t *testing.T) {
	s := newAskEnv(t)
	_, out, _ := s.run("", "--show")
	if !strings.Contains(out, "Colors:          auto, off in this window") {
		t.Errorf("show: %q", out)
	}
	s.env["NO_COLOR"] = "1"
	_, out, _ = s.run("", "--show")
	if !strings.Contains(out, "Colors:          never (set by NO_COLOR)\n") {
		t.Errorf("show with NO_COLOR: %q", out)
	}
}
