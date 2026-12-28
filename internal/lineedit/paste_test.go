package lineedit

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

const pasteStart = "\x1b[200~"

func paste(s string) string { return pasteStart + s + pasteEnd }

func TestBracketedPaste(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"lines stay together", paste("one\rtwo\rthree") + "\r", "one\ntwo\nthree"},
		{"crlf and lf", paste("a\r\nb\nc") + "\r", "a\nb\nc"},
		{"blank lines kept", paste("a\r\rb") + "\r", "a\n\nb"},
		{"tabs kept", paste("\tif x {\r\t}") + "\r", "\tif x {\n\t}"},
		{"typed around it", "say: " + paste("x\ry") + "!\r", "say: x\ny!"},
		{"in the middle", "ad" + left + paste("b\rc") + "\r", "ab\ncd"},
		{"two pastes", paste("a\r") + paste("b") + "\r", "a\nb"},
		{"empty paste", "a" + paste("") + "b\r", "ab"},
		{"utf8", paste("caf\u00e9 \u65e5\r\U0001F44B") + "\r", "caf\u00e9 \u65e5\n\U0001F44B"},
		{"escape codes dropped", paste("\x1b[31mred\x1b[0m\x07\x1bx") + "\r", "redx"},
		{"key codes do nothing", paste("ab\x1b[D\x15\x04c") + "\r", "abc"},
		{"backspace over a line break", paste("a\r") + bs + "b\r", "ab"},
		{"alt-enter", "a\x1b\rb\r", "a\nb"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := readOne(t, c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestPasteWithoutEndMark(t *testing.T) {
	// Ctrl-C must still work.
	e, _ := newEditor(pasteStart+"abc\x03", 80, nil)
	if got, err := e.ReadLine("> "); !errors.Is(err, ErrInterrupted) || got != "abc" {
		t.Errorf("Ctrl-C: %q, %v", got, err)
	}
	// Input that ends mid-paste returns what arrived.
	e, _ = newEditor(pasteStart+"a\rb", 80, nil)
	if got, err := e.ReadLine("> "); err != nil || got != "a\nb" {
		t.Errorf("end of input: %q, %v", got, err)
	}
}

func TestPasteModeSwitchedOnAndOff(t *testing.T) {
	for _, in := range []string{"hi\r", "hi\x03", "\x04"} {
		e, out := newEditor(in, 80, nil)
		e.BracketedPaste = true
		e.ReadLine("> ")
		if s := out.String(); !strings.HasPrefix(s, pasteOn) || !strings.HasSuffix(s, pasteOff) {
			t.Errorf("input %q: output %q", in, s)
		}
	}
	e, out := newEditor("hi\r", 80, nil)
	e.ReadLine("> ")
	if strings.Contains(out.String(), "2004") {
		t.Errorf("asked for bracketed paste though it is off: %q", out.String())
	}
}

func TestPasteDisplay(t *testing.T) {
	e, out := newEditor("", 80, nil)
	// The paste and Enter arrive separately, so the line is drawn between.
	e.In = bufio.NewReader(io.MultiReader(strings.NewReader(paste("a\r\tb")), strings.NewReader("\r")))
	e.ReadLine("> ")
	if s := out.String(); !strings.Contains(s, "> a\u00b6 b\x1b[K\r\x1b[6C") {
		t.Errorf("line break and tab not shown in one column each: %q", s)
	}
	if s := out.String(); !strings.HasSuffix(s, "\r> a\x1b[K\r\n\tb\x1b[K\r\n") {
		t.Errorf("sent text not shown as lines: %q", s)
	}

	// Long pastes are summed up, and drawn once rather than per line.
	e, out = newEditor(paste(strings.Repeat("line\r", 500))+"\r", 80, nil)
	got, _ := e.ReadLine("> ")
	if strings.Count(got, "\n") != 500 {
		t.Errorf("%d line breaks", strings.Count(got, "\n"))
	}
	if s := out.String(); !strings.HasSuffix(s, "... (490 more lines)\r\n") || len(s) > 1000 {
		t.Errorf("long paste echo (%d bytes): %q", len(s), s)
	}
}

func TestPasteTooLong(t *testing.T) {
	e, _ := newEditor("ab"+left+paste(strings.Repeat("x", MaxLine+100))+"\rnext\r", 80, nil)
	got, err := e.ReadLine("> ")
	if err != nil || len(got) != MaxLine || got[0] != 'a' || got[MaxLine-1] != 'b' {
		t.Fatalf("%d characters, %v", len(got), err)
	}
	if e.Dropped != 102 {
		t.Errorf("Dropped = %d, want 102", e.Dropped)
	}
	if got, _ := e.ReadLine("> "); got != "next" || e.Dropped != 0 {
		t.Errorf("next line %q, Dropped %d", got, e.Dropped)
	}
}

func TestMultiLineHistory(t *testing.T) {
	h := &History{}
	h.Add("a\nb")
	h.Add("\n \n") // blank: skipped
	e, _ := newEditor(up+"c\r", 80, h)
	if got, _ := e.ReadLine("> "); got != "a\nbc" {
		t.Errorf("got %q", got)
	}
}
