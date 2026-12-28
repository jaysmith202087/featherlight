package lineedit

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
)

// Key sequences as terminals send them.
const (
	up        = "\x1b[A"
	down      = "\x1b[B"
	right     = "\x1b[C"
	left      = "\x1b[D"
	home      = "\x1b[H"
	end       = "\x1b[F"
	homeTilde = "\x1b[1~"
	endTilde  = "\x1b[4~"
	homeSS3   = "\x1bOH"
	endSS3    = "\x1bOF"
	del       = "\x1b[3~"
	ctrlLeft  = "\x1b[1;5D"
	ctrlRight = "\x1b[1;5C"
	altB      = "\x1bb"
	altF      = "\x1bf"
	altD      = "\x1bd"
	bs        = "\x7f"
)

func newEditor(input string, width int, h *History) (*Editor, *strings.Builder) {
	var out strings.Builder
	return &Editor{
		In:      bufio.NewReader(strings.NewReader(input)),
		Out:     &out,
		Width:   func() int { return width },
		History: h,
	}, &out
}

func readOne(t *testing.T, input string) string {
	t.Helper()
	e, _ := newEditor(input, 80, nil)
	got, err := e.ReadLine("> ")
	if err != nil {
		t.Fatalf("ReadLine(%q): %v", input, err)
	}
	return got
}

func TestEditing(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "hello\r", "hello"},
		{"newline enter", "hello\n", "hello"},
		{"crlf enter", "hi\r\n", "hi"},
		{"backspace", "helxx" + bs + bs + "lo\r", "hello"},
		{"ctrl-h backspace", "ab\x08c\r", "ac"},
		{"backspace at start", bs + "x\r", "x"},
		{"left insert", "hllo" + left + left + left + "e\r", "hello"},
		{"right", "ac" + left + left + right + "b\r", "abc"},
		{"right at end", "ab" + right + right + "c\r", "abc"},
		{"ctrl-b ctrl-f", "ac\x02b\x06d\r", "abcd"},
		{"home end", "bc" + home + "a" + end + "d\r", "abcd"},
		{"home end tilde", "bc" + homeTilde + "a" + endTilde + "d\r", "abcd"},
		{"home end ss3", "bc" + homeSS3 + "a" + endSS3 + "d\r", "abcd"},
		{"home end 7 8", "bc\x1b[7~a\x1b[8~d\r", "abcd"},
		{"ctrl-a ctrl-e", "bc\x01a\x05d\r", "abcd"},
		{"delete", "abxc" + left + left + del + "\r", "abc"},
		{"delete at end", "abc" + del + "\r", "abc"},
		{"ctrl-d mid-line deletes", "abxc" + left + left + "\x04\r", "abc"},
		{"ctrl-u", "junk text" + left + left + left + left + "\x15\r", "text"},
		{"ctrl-k", "keep this" + left + left + left + left + left + "\x0b\r", "keep"},
		{"ctrl-w", "one two  three\x17\r", "one two  "},
		{"ctrl-w twice with punctuation", "say: hello, world!\x17\x17\r", "say: "},
		{"alt-backspace", "one two\x1b\x7f\r", "one "},
		{"word left right", "one two three" + ctrlLeft + ctrlLeft + "X" + ctrlRight + "Y\r", "one XtwoY three"},
		{"alt-b alt-f", "one two" + altB + "[" + altF + "]\r", "one [two]"},
		{"alt-d", "one two three" + home + altF + altD + "\r", "one three"},
		{"ctrl-delete", "one two three" + home + "\x1b[3;5~\r", " two three"},
		{"transpose", "teh" + left + "\x14\r", "the"},
		{"transpose at end", "ab\x14\r", "ba"},
		{"tab becomes spaces", "a\tb\r", "a    b"},
		{"other control keys ignored", "a\x07\x0e\x10\x1ab\r", "ab"},
		{"unknown escape ignored", "a\x1b[99zb\x1b[15~c\r", "abc"},
		{"utf8", "café ☕ 👋\r", "café ☕ 👋"},
		{"utf8 edit", "naïe" + left + "v\r", "naïve"},
		{"utf8 backspace", "日本語" + bs + "\r", "日本"},
		{"broken utf8 dropped", "a\xc3b\xffc\r", "abc"},
		{"combining mark kept", "e\u0301\r", "e\u0301"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := readOne(t, c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestInterruptAndEOF(t *testing.T) {
	e, out := newEditor("some text\x03", 80, nil)
	got, err := e.ReadLine("> ")
	if !errors.Is(err, ErrInterrupted) || got != "some text" {
		t.Errorf("Ctrl-C: got %q, %v", got, err)
	}
	if !strings.HasSuffix(out.String(), "^C\r\n") {
		t.Errorf("Ctrl-C output %q; want it to end with ^C and a new line", out.String())
	}

	e, _ = newEditor("\x04", 80, nil)
	if got, err := e.ReadLine("> "); err != io.EOF || got != "" {
		t.Errorf("Ctrl-D on empty line: got %q, %v; want EOF", got, err)
	}

	e, _ = newEditor("", 80, nil)
	if _, err := e.ReadLine("> "); err != io.EOF {
		t.Errorf("end of input: %v; want EOF", err)
	}

	// Input that ends without Enter still returns the line.
	e, _ = newEditor("last words", 80, nil)
	if got, err := e.ReadLine("> "); err != nil || got != "last words" {
		t.Errorf("unterminated line: got %q, %v", got, err)
	}
}

func TestSuccessiveLinesShareInput(t *testing.T) {
	e, _ := newEditor("first\rsecond\r\nthird\n", 80, nil)
	for _, want := range []string{"first", "second", "third"} {
		got, err := e.ReadLine("> ")
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
}

func TestHistory(t *testing.T) {
	h := &History{}
	h.Add("first")
	h.Add("second")

	cases := []struct{ name, in, want string }{
		{"up once", up + "\r", "second"},
		{"up twice", up + up + "\r", "first"},
		{"up past the top stays", up + up + up + up + "\r", "first"},
		{"up then down", up + up + down + "\r", "second"},
		{"draft kept", "draft" + up + down + "\r", "draft"},
		{"down at bottom does nothing", "x" + down + "\r", "x"},
		{"ctrl-p ctrl-n", "\x10\x10\x0e\r", "second"},
		{"edit recalled line", up + "!\r", "second!"},
		{"edits kept while browsing", up + "!" + up + down + "\r", "second!"},
		{"ss3 arrows", "\x1bOA\r", "second"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEditor(c.in, 80, h)
			got, err := e.ReadLine("> ")
			if err != nil || got != c.want {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
	// Browsing never changes the stored history.
	if got := strings.Join(h.Lines(), "|"); got != "first|second" {
		t.Errorf("history changed to %q", got)
	}
}

func TestHistoryAdd(t *testing.T) {
	h := &History{Max: 3}
	for _, s := range []string{"a", "", "   ", "b", "b", "c", "d"} {
		h.Add(s)
	}
	if got := strings.Join(h.Lines(), "|"); got != "b|c|d" {
		t.Errorf("history = %q; want b|c|d (blanks and repeats skipped, oldest dropped)", got)
	}
	if h.Len() != 3 {
		t.Errorf("Len = %d", h.Len())
	}
	h2 := &History{}
	for i := 0; i < DefaultHistorySize+10; i++ {
		h2.Add(strings.Repeat("x", i+1))
	}
	if h2.Len() != DefaultHistorySize {
		t.Errorf("default cap: Len = %d", h2.Len())
	}
}

func TestNoHistoryIgnoresArrows(t *testing.T) {
	if got := readOne(t, "ab"+up+down+"c\r"); got != "abc" {
		t.Errorf("got %q", got)
	}
}

func TestMaxLine(t *testing.T) {
	in := strings.Repeat("é", MaxLine+100) + "\r"
	e, out := newEditor(in, 80, nil)
	got, err := e.ReadLine("> ")
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(got)); n != MaxLine {
		t.Errorf("length = %d characters, want %d", n, MaxLine)
	}
	// A paste arrives in bursts: the editor should redraw about once per
	// 4 KB read, not per key.
	if n := strings.Count(out.String(), "\x1b[K"); n > len(in)/4096+5 {
		t.Errorf("%d redraws for one pasted line; want only a few", n)
	}
}

var csiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// screen returns what the last redraw shows (the text after the last "\r"
// that starts a redraw) and the cursor column it leaves.
func lastFrame(t *testing.T, out string) (text string, col int) {
	t.Helper()
	// A frame is "\r" prompt text ESC[K "\r" [ESC[nC].
	i := strings.LastIndex(out, "\x1b[K")
	if i < 0 {
		t.Fatalf("no redraw in %q", out)
	}
	start := strings.LastIndex(out[:i], "\r")
	text = out[start+1 : i]
	rest := out[i+len("\x1b[K"):]
	if m := regexp.MustCompile(`^\r\x1b\[(\d+)C`).FindStringSubmatch(rest); m != nil {
		for _, d := range m[1] {
			col = col*10 + int(d-'0')
		}
	}
	return text, col
}

// stopReader returns its input and then errStop, like a terminal where the
// user has stopped typing, so the last frame drawn can be inspected.
var errStop = errors.New("stop")

type stopReader struct{ r io.Reader }

func (s stopReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err == io.EOF {
		return n, errStop
	}
	return n, err
}

func frameAfter(t *testing.T, input string, width int) (string, int) {
	t.Helper()
	e, out := newEditor("", width, nil)
	e.In = bufio.NewReader(stopReader{strings.NewReader(input)})
	if _, err := e.ReadLine("> "); !errors.Is(err, errStop) {
		t.Fatalf("ReadLine err %v", err)
	}
	for _, l := range strings.Split(csiRe.ReplaceAllString(out.String(), ""), "\r") {
		if StringWidth(l) > width-1 {
			t.Errorf("a redraw is %d columns wide, more than width-1: %q", StringWidth(l), l)
		}
	}
	return lastFrame(t, out.String())
}

func TestRedrawCursorColumn(t *testing.T) {
	cases := []struct {
		name, in, text string
		col            int
	}{
		{"ascii", "hello" + left + left, "> hello", 5},
		{"wide chars", "日本語" + left, "> 日本語", 6},
		{"emoji", "a👋b" + left, "> a👋b", 5},
		{"combining", "e\u0301x" + left, "> e\u0301x", 3},
		{"home", "abc" + home, "> abc", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text, col := frameAfter(t, c.in, 80)
			if text != c.text || col != c.col {
				t.Errorf("frame %q col %d; want %q col %d", text, col, c.text, c.col)
			}
		})
	}
}

func TestHorizontalScroll(t *testing.T) {
	// Width 20, prompt "> " (2): 17 columns for text, last column empty.
	long := "abcdefghijklmnopqrstuvwxyz"
	text, col := frameAfter(t, long, 20)
	if text != "> jklmnopqrstuvwxyz" || col != 19 {
		t.Errorf("scrolled frame %q col %d", text, col)
	}
	// Going home scrolls back to the start.
	text, col = frameAfter(t, long+home, 20)
	if text != "> abcdefghijklmnopq" || col != 2 {
		t.Errorf("home frame %q col %d", text, col)
	}
	// Wide characters scroll by whole characters and never split.
	text, col = frameAfter(t, strings.Repeat("日", 12), 20)
	if text != "> "+strings.Repeat("日", 8) || col != 18 {
		t.Errorf("wide scroll frame %q col %d", text, col)
	}
}

func TestEnterRedrawsWholeLine(t *testing.T) {
	long := strings.Repeat("word ", 10) + "end"
	e, out := newEditor(long+"\r", 20, nil)
	if _, err := e.ReadLine("> "); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "\r> "+long+"\x1b[K\r\n") {
		t.Errorf("final output %q; want the whole line redrawn", out.String()[len(out.String())-40:])
	}
}

func TestClearScreen(t *testing.T) {
	e, out := newEditor("ab\x0cc\r", 80, nil)
	got, _ := e.ReadLine("> ")
	if got != "abc" || !strings.Contains(out.String(), "\x1b[H\x1b[2J") {
		t.Errorf("got %q, output %q", got, out.String())
	}
}

func TestDefaultWidth(t *testing.T) {
	e := &Editor{}
	if e.width() != 80 {
		t.Error("nil Width isn't 80")
	}
	e.Width = func() int { return 3 }
	if e.width() != 80 {
		t.Error("tiny width isn't replaced by 80")
	}
}

func TestRuneWidth(t *testing.T) {
	cases := map[rune]int{
		'a': 1, 'é': 1, '\u0301': 0, '\u200d': 0, '\ufe0f': 0,
		'日': 2, '한': 2, 'Ａ': 2, '👋': 2, '☕': 2, '→': 1, 'ж': 1, 'α': 1,
		0x20000: 2, 0x3099: 0,
	}
	for r, want := range cases {
		if got := RuneWidth(r); got != want {
			t.Errorf("RuneWidth(%U) = %d, want %d", r, got, want)
		}
	}
	if got := StringWidth("> 日本 ok"); got != 9 {
		t.Errorf("StringWidth = %d", got)
	}
	// The wide table must be sorted and non-overlapping for the binary search.
	for i := 1; i < len(wide); i++ {
		if wide[i].lo <= wide[i-1].hi || wide[i].lo > wide[i].hi {
			t.Errorf("wide table out of order at %d: %X-%X after %X-%X", i, wide[i].lo, wide[i].hi, wide[i-1].lo, wide[i-1].hi)
		}
	}
}

func TestColoredPromptTakesItsVisibleWidth(t *testing.T) {
	if got := VisibleWidth("\x1b[1;32mYou:\x1b[0m "); got != 5 {
		t.Errorf("VisibleWidth of a colored prompt = %d, want 5", got)
	}
	if got := VisibleWidth("日\x1b[mx"); got != 3 {
		t.Errorf("VisibleWidth = %d, want 3", got)
	}
	// A colored prompt must scroll a long line exactly like a plain one.
	long := "abcdefghijklmnopqrstuvwxyz"
	e, out := newEditor("", 20, nil)
	e.In = bufio.NewReader(stopReader{strings.NewReader(long)})
	if _, err := e.ReadLine("\x1b[32m> \x1b[0m"); !errors.Is(err, errStop) {
		t.Fatalf("ReadLine err %v", err)
	}
	text, col := lastFrame(t, out.String())
	text = strings.NewReplacer("\x1b[32m", "", "\x1b[0m", "").Replace(text)
	if text != "> jklmnopqrstuvwxyz" || col != 19 {
		t.Errorf("colored prompt frame %q col %d", text, col)
	}
	if !strings.Contains(out.String(), "\x1b[32m> \x1b[0m") {
		t.Error("prompt colors not written")
	}
}
