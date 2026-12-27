package cli

import (
	"io"
	"os"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/lineedit"
	"github.com/jaysmith202087/featherlight/internal/term"
)

// waitMarker is shown on a terminal while Claude hasn't sent any text yet,
// and erased with backspaces (which every console understands, including
// the Windows 7 one) when the first text arrives.
const waitMarker = "..."

// tabStop is the tab width used when a reply is wrapped.
const tabStop = 8

// minWrapWidth is the narrowest window replies are wrapped for; narrower
// than this, wrapping does more harm than good and the terminal's own
// wrapping is left to it.
const minWrapWidth = 20

// replyWriter prints a reply as it streams in.
//
// On a terminal it:
//   - wraps lines at spaces to fit the window, so words aren't split across
//     lines (lines inside ``` code blocks are never wrapped, so copied code
//     stays intact; list items and indented lines wrap with a hanging indent);
//   - drops control characters, so a reply can't move the cursor, change
//     the window title or otherwise send commands to the terminal;
//   - shows "..." until the first text arrives.
//
// When output goes to a pipe or a file the text is passed through exactly
// as received.
type replyWriter struct {
	out      *lineEndWriter
	terminal bool
	width    int // wrap before this column; 0 means don't wrap

	marker string // the wait marker or status on screen, if any

	col       int    // current column on screen
	word      []rune // the word being collected (no spaces)
	wordW     int    // its width in columns
	spaces    int    // spaces waiting to be written before the word
	lineStart bool   // nothing but indentation written since a real newline
	lineWords int    // words written on this line since the last real newline
	firstWord string // the first word of the current line
	hang      int    // indent for wrapped continuation lines
	inCode    bool   // inside a ``` fenced block

	// canShow reports which characters the terminal can draw (nil: all).
	// Others are replaced with a plain-text look-alike (see fallbackText),
	// so a Windows 7 console with a raster font shows "--" instead of "?"
	// for a dash and "e" for an "ě" its code page lacks.
	canShow func(rune) bool
}

// newReplyWriter returns a writer for a reply printed to w, starting at
// column startCol (after a label such as "Claude: "). terminal and width
// say whether w is a terminal and how wide it is (0 if unknown).
func newReplyWriter(w io.Writer, terminal bool, width, startCol int) *replyWriter {
	r := &replyWriter{out: &lineEndWriter{w: w}, terminal: terminal, col: startCol, lineStart: startCol == 0}
	if terminal && width > minWrapWidth {
		// Stop one column short: writing into the last column makes some
		// consoles (Windows among them) wrap early and leave a blank line.
		r.width = width - 1
	}
	return r
}

// replyTerminal reports whether replies printed to env.Stdout go to a
// terminal, and its width in columns (0 if unknown).
func replyTerminal(env Env) (bool, int) {
	if env.forceTerminal {
		return true, env.forceWidth
	}
	f, ok := env.Stdout.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return false, 0
	}
	return true, term.Width(f)
}

// start shows the wait marker (terminals only), in place of any status.
func (r *replyWriter) start() {
	if r.terminal {
		r.stopWaiting()
		r.show(waitMarker)
	}
}

// status replaces the wait marker with the first of texts that fits on the
// rest of the line (so backspaces can erase it again), or leaves the marker
// if none does. It returns false when output isn't a terminal: the caller
// then has to tell the user some other way. texts must be plain ASCII.
func (r *replyWriter) status(texts ...string) bool {
	if !r.terminal {
		return false
	}
	width := r.width
	if width == 0 {
		width = 79 // unknown: assume the classic 80 columns
	}
	for _, s := range texts {
		if r.col+len(s) < width {
			r.stopWaiting()
			r.show(s)
			break
		}
	}
	return true
}

func (r *replyWriter) show(marker string) {
	io.WriteString(r.out.w, marker)
	r.marker = marker
}

// stopWaiting erases the wait marker or status if one is showing.
func (r *replyWriter) stopWaiting() {
	if n := len(r.marker); n > 0 {
		back := strings.Repeat("\b", n)
		io.WriteString(r.out.w, back+strings.Repeat(" ", n)+back)
		r.marker = ""
	}
}

// wrote reports whether any reply text has been printed.
func (r *replyWriter) wrote() bool { return r.out.wrote || len(r.word) > 0 }

// WriteString prints the next piece of the reply.
func (r *replyWriter) WriteString(s string) {
	if s == "" {
		return
	}
	if !r.terminal {
		io.WriteString(r.out, s)
		return
	}
	for _, c := range s {
		if r.canShow != nil && c >= 0x80 && !r.canShow(c) {
			for _, f := range fallbackText(c) {
				r.rune(f)
			}
			continue
		}
		r.rune(c)
	}
}

// finish prints anything still held back, erases the wait marker and makes
// sure the reply ends with a newline (if any of it was printed).
func (r *replyWriter) finish() {
	r.stopWaiting()
	r.flushWord()
	r.out.finish()
}

func (r *replyWriter) rune(c rune) {
	switch {
	case c == '\n':
		r.flushWord()
		r.spaces = 0 // trailing spaces aren't worth printing
		r.emit("\n")
		r.col, r.lineStart, r.lineWords, r.firstWord, r.hang = 0, true, 0, "", 0
		return
	case c == ' ':
		r.flushWord()
		r.spaces++
		return
	case c == '\t':
		r.flushWord()
		r.spaces += tabStop - (r.col+r.spaces)%tabStop
		return
	case unsafeRune(c):
		return
	}
	if r.width == 0 {
		// No wrapping: write spaces and characters straight through.
		r.emit(strings.Repeat(" ", r.spaces) + string(c))
		r.col += r.spaces + lineedit.RuneWidth(c)
		r.spaces = 0
		return
	}
	w := lineedit.RuneWidth(c)
	if len(r.word) > 0 && r.wordW+w > r.width-r.hang && !r.inCode {
		// A word longer than a whole line (a long link, or text in a
		// language written without spaces): break it where it overflows.
		r.flushWord()
	}
	r.word = append(r.word, c)
	r.wordW += w
}

// flushWord writes the collected word, starting a new line first if it
// doesn't fit on this one.
func (r *replyWriter) flushWord() {
	if len(r.word) == 0 {
		return
	}
	word := string(r.word)
	atStart := r.lineStart
	if r.lineWords == 0 && (strings.HasPrefix(word, "```") || strings.HasPrefix(word, "~~~")) {
		r.inCode = !r.inCode
	}
	if r.lineWords == 1 && isListMarker(r.firstWord) {
		// "- item" or "2. item": wrapped lines line up with the text.
		r.hang = r.col + r.spaces
		if r.width > 0 && r.hang > r.width/2 {
			r.hang = 0
		}
	}
	switch {
	case r.width == 0 || r.inCode || r.col+r.spaces+r.wordW <= r.width:
		r.emit(strings.Repeat(" ", r.spaces) + word)
		r.col += r.spaces + r.wordW
	case r.lineStart:
		// Indentation alone fills the line: keep the word on it anyway.
		r.emit(strings.Repeat(" ", r.spaces) + word)
		r.col += r.spaces + r.wordW
	default:
		r.emit("\n" + strings.Repeat(" ", r.hang) + word)
		r.col = r.hang + r.wordW
	}
	if r.lineWords == 0 {
		r.firstWord = word
		if atStart && r.hang == 0 && !r.inCode {
			r.hang = r.col - r.wordW // continuation lines keep the indentation
			if r.width > 0 && r.hang > r.width/2 {
				r.hang = 0
			}
		}
	}
	r.lineWords++
	r.lineStart = false
	r.spaces = 0
	r.word = r.word[:0]
	r.wordW = 0
}

func (r *replyWriter) emit(s string) {
	r.stopWaiting()
	io.WriteString(r.out, s)
}

// isListMarker reports whether w starts a Markdown list item: "-", "*",
// "+", "1." or "1)".
func isListMarker(w string) bool {
	switch w {
	case "-", "*", "+", "•":
		return true
	}
	if len(w) < 2 || len(w) > 4 {
		return false
	}
	last := w[len(w)-1]
	if last != '.' && last != ')' {
		return false
	}
	for _, d := range w[:len(w)-1] {
		if d < '0' || d > '9' {
			return false
		}
	}
	return true
}

// unsafeRune reports whether c is a control character that shouldn't reach
// a terminal: ESC (which starts terminal commands), other C0 and C1
// controls, DEL, and the carriage return (a reply's "\r\n" prints as "\n").
func unsafeRune(c rune) bool {
	switch {
	case c < 0x20, c == 0x7f:
		return true
	case c >= 0x80 && c <= 0x9f:
		return true
	}
	return false
}
