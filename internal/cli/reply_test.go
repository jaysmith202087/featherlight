package cli

import (
	"math/rand"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jaysmith202087/featherlight/internal/lineedit"
)

// waitErase is what erases waitMarker.
const waitErase = "\b\b\b   \b\b\b"

// render feeds text to a replyWriter in pieces of size chunk (runes; 0 means
// all at once) and returns what reached the screen.
func render(text string, terminal bool, width, startCol, chunk int) string {
	var b strings.Builder
	r := newReplyWriter(&b, terminal, width, startCol)
	if chunk <= 0 {
		r.WriteString(text)
	} else {
		rs := []rune(text)
		for i := 0; i < len(rs); i += chunk {
			j := i + chunk
			if j > len(rs) {
				j = len(rs)
			}
			r.WriteString(string(rs[i:j]))
		}
	}
	r.finish()
	return b.String()
}

func TestReplyWriterPipeIsUntouched(t *testing.T) {
	text := "Hi \x1b[31mred\x1b[0m\r\n\ttab   spaces " + strings.Repeat("word ", 50)
	if got := render(text, false, 40, 0, 3); got != text+"\n" {
		t.Errorf("pipe output changed:\n%q\nwant\n%q", got, text+"\n")
	}
}

func TestReplyWriterDropsControlCharacters(t *testing.T) {
	// "\u009b" is the C1 control CSI; a lone "\x9b" byte (not UTF-8)
	// must not reach the terminal raw either, and prints as U+FFFD.
	in := "a\x1b]0;pwned\x07b\x1b[2Jc\r\nd\u009be\x9bx\x7ff\x00g\u00e9\u2603"
	got := render(in, true, 0, 0, 1)
	want := "a]0;pwnedb[2Jc\nde\uFFFDx" + "fg\u00e9\u2603\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, r := range got {
		if r != '\n' && (r < 0x20 || (r >= 0x7f && r <= 0x9f)) {
			t.Errorf("control character %U reached the terminal", r)
		}
	}
}

func TestReplyWriterWaitMarker(t *testing.T) {
	var b strings.Builder
	r := newReplyWriter(&b, true, 80, 8)
	r.start()
	if b.String() != waitMarker {
		t.Fatalf("after start: %q", b.String())
	}
	r.WriteString("Hello there")
	r.finish()
	if got, want := b.String(), waitMarker+waitErase+"Hello there\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// No text at all: the marker is erased and no newline is added.
	b.Reset()
	r = newReplyWriter(&b, true, 80, 8)
	r.start()
	r.finish()
	if got := b.String(); got != waitMarker+waitErase || r.wrote() {
		t.Errorf("empty reply: %q, wrote=%v", got, r.wrote())
	}

	// Not a terminal: no marker.
	b.Reset()
	r = newReplyWriter(&b, false, 80, 0)
	r.start()
	r.WriteString("x")
	r.finish()
	if b.String() != "x\n" {
		t.Errorf("pipe: %q", b.String())
	}
}

func TestReplyWriterWraps(t *testing.T) {
	text := "Old laptops can still do useful work: browsing, writing, chatting with Claude, and acting as a small home server for files."
	got := render(text, true, 30, 8, 0)
	want := "" +
		"Old laptops can still\n" +
		"do useful work: browsing,\n" +
		"writing, chatting with\n" +
		"Claude, and acting as a small\n" +
		"home server for files.\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestReplyWriterKeepsIndentAndHangsLists(t *testing.T) {
	text := "Steps:\n- Back up your files to a USB stick first\n12. Then install a light Linux like antiX\n    indented text that is long enough to wrap\n"
	got := render(text, true, 25, 0, 0)
	want := "" +
		"Steps:\n" +
		"- Back up your files to\n" +
		"  a USB stick first\n" +
		"12. Then install a light\n" +
		"    Linux like antiX\n" +
		"    indented text that\n" +
		"    is long enough to\n" +
		"    wrap\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestReplyWriterLeavesCodeBlocksAlone(t *testing.T) {
	code := "    for i := 0; i < 10; i++ { fmt.Println(\"a long line of code that must not wrap\") }"
	text := "Here:\n```go\n" + code + "\n```\nAfter the code comes ordinary text that wraps again."
	got := render(text, true, 30, 0, 2)
	if !strings.Contains(got, "\n"+code+"\n") {
		t.Errorf("code line was changed:\n%s", got)
	}
	if !strings.HasSuffix(got, "```\nAfter the code comes ordinary\ntext that wraps again.\n") {
		t.Errorf("text after the code block isn't wrapped:\n%s", got)
	}
}

func TestReplyWriterBreaksLongWords(t *testing.T) {
	url := "https://example.com/" + strings.Repeat("abcdefghij", 8)
	got := render("See "+url+" for more.", true, 30, 0, 5)
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if w := lineedit.StringWidth(line); w > 29 {
			t.Errorf("line %q is %d columns, want <= 29", line, w)
		}
	}
	if !strings.Contains(strings.Replace(got, "\n", "", -1), url) {
		t.Errorf("URL lost characters:\n%s", got)
	}
}

func TestReplyWriterWideCharacters(t *testing.T) {
	text := strings.Repeat("日本語のテキスト", 10) // no spaces, 2 columns each
	got := render(text, true, 21, 0, 1)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("not wrapped: %q", got)
	}
	for _, line := range lines {
		if w := lineedit.StringWidth(line); w > 20 {
			t.Errorf("line %q is %d columns, want <= 20", line, w)
		}
	}
	if strings.Join(lines, "") != text {
		t.Errorf("characters lost or changed")
	}
}

func TestReplyWriterNarrowWindowDoesntWrap(t *testing.T) {
	text := "a b c d e f g h i j k l m n o p q r s t u v w x y z"
	if got := render(text, true, 15, 0, 0); got != text+"\n" {
		t.Errorf("got %q", got)
	}
}

func TestIsListMarker(t *testing.T) {
	for _, w := range []string{"-", "*", "+", "•", "1.", "12)", "100."} {
		if !isListMarker(w) {
			t.Errorf("%q should be a list marker", w)
		}
	}
	for _, w := range []string{"", "--", "a.", "1", "12345.", "1.2", "Steps:"} {
		if isListMarker(w) {
			t.Errorf("%q isn't a list marker", w)
		}
	}
}

// TestReplyWriterProperties checks, on random text in random chunks, that
// wrapping never changes the words, never splits a word that fits on a
// line, never makes a line too long, and doesn't depend on how the stream
// was chunked.
func TestReplyWriterProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	words := []string{"a", "old", "laptop", "Claude", "café", "☕", "日本", "supercalifragilistic",
		"-", "1.", "\n", "\n\n", "  ", "\t", "https://example.org/a/very/long/path/that/keeps/going/on"}
	for iter := 0; iter < 300; iter++ {
		var sb strings.Builder
		n := 5 + rng.Intn(80)
		for i := 0; i < n; i++ {
			sb.WriteString(words[rng.Intn(len(words))])
			if rng.Intn(3) > 0 {
				sb.WriteByte(' ')
			}
		}
		text := sb.String()
		width := 22 + rng.Intn(60)
		start := rng.Intn(10)
		whole := render(text, true, width, start, 0)
		chunked := render(text, true, width, start, 1+rng.Intn(7))
		if whole != chunked {
			t.Fatalf("output depends on chunking for %q:\n%q\n%q", text, whole, chunked)
		}
		if strip(whole) != strip(text) {
			t.Fatalf("text changed:\n%q\n%q", text, whole)
		}
		for i, line := range strings.Split(whole, "\n") {
			w := lineedit.StringWidth(line)
			if i == 0 {
				w += start
			}
			if w > width-1 && strings.ContainsAny(strings.TrimSpace(line), " ") {
				t.Fatalf("width %d: line %q is %d columns (text %q)", width, line, w, text)
			}
		}
	}
}

// strip removes all white space, which wrapping is allowed to change.
func strip(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func TestReplyWriterValidUTF8(t *testing.T) {
	got := render("ok \xff\xfe bytes", true, 40, 0, 1)
	if !utf8.ValidString(got) || got != "ok \uFFFD\uFFFD bytes\n" {
		t.Errorf("got %q", got)
	}
}
