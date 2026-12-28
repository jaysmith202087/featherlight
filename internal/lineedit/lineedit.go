// Package lineedit is a small line editor for terminals in raw mode: arrow
// keys, Home/End, Backspace/Delete, word moves, Emacs-style Ctrl keys and
// Up/Down history, for any width of character (accents, CJK, emoji).
//
// It is written for old machines and old terminals: it uses only a handful
// of escape sequences that every VT100-compatible terminal understands
// (carriage return, erase to end of line, cursor right), and a line longer
// than the screen scrolls sideways instead of wrapping, so redrawing never
// depends on knowing how the terminal wraps.
//
// A line can hold line breaks: text pasted into a terminal with "bracketed
// paste" (most terminals since about 2010) goes in as one piece instead of
// each pasted line acting as Enter, and Alt-Enter adds a line break by hand.
// While editing, line breaks are shown as a paragraph mark.
//
// The caller puts the terminal in raw mode (see internal/term) around each
// ReadLine call. The editor itself only reads bytes and writes text, so it is
// tested by feeding it key sequences.
package lineedit

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrInterrupted is returned by ReadLine when Ctrl-C is pressed. The text
// typed so far is returned with it.
var ErrInterrupted = errors.New("interrupted")

// MaxLine caps the length of one entry (typed or pasted), in characters, so
// a runaway paste can't use up a small laptop's memory. Anything past it is
// left out and counted in Editor.Dropped.
const MaxLine = 256 << 10

// NewlineMark is shown in place of a line break while editing. It is in
// every old terminal font, including the Linux console's.
const NewlineMark = '\u00b6'

// maxEcho is how many lines of a multi-line entry are repeated on screen
// once it is sent; the rest is summed up, so a long paste doesn't scroll the
// conversation away.
const maxEcho = 10

// Escape sequences for bracketed paste. Terminals that don't know it ignore
// the request.
const (
	pasteOn  = "\x1b[?2004h"
	pasteOff = "\x1b[?2004l"
	pasteEnd = "\x1b[201~"
)

// Editor reads lines from a terminal in raw mode.
type Editor struct {
	In  *bufio.Reader
	Out io.Writer
	// Width returns the terminal width in columns. nil, or a result below
	// 10, means 80.
	Width func() int
	// History holds earlier lines for Up/Down. nil means no history.
	History *History
	// BracketedPaste asks the terminal to mark pasted text, so a paste of
	// several lines becomes one entry. (Marked pastes are understood even
	// when this is off.)
	BracketedPaste bool
	// Dropped is how many characters the last ReadLine left out because
	// the entry was longer than MaxLine.
	Dropped int
}

// key is one decoded key press.
type key int

const (
	keyNone key = iota
	keyRune
	keyEnter
	keyBackspace
	keyDelete
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyWordLeft
	keyWordRight
	keyDeleteWordBack
	keyDeleteWordForward
	keyKillToStart
	keyKillToEnd
	keyClearScreen
	keyInterrupt
	keyEOF // Ctrl-D
	keyTab
	keyTranspose
	keyNewline // Alt-Enter
	keyPaste   // start of a bracketed paste
)

// state is the line being edited.
type state struct {
	buf    []rune
	pos    int // cursor, as an index into buf
	scroll int // first rune shown on screen
	prompt string
	pw     int // prompt width in columns
}

// ReadLine shows prompt and reads one line. It returns the line without
// its ending; it holds "\n" only where text was pasted or Alt-Enter pressed. Ctrl-C returns the text so far and ErrInterrupted; Ctrl-D on an
// empty line (or the end of input) returns io.EOF.
func (e *Editor) ReadLine(prompt string) (string, error) {
	s := &state{prompt: prompt, pw: VisibleWidth(prompt)}
	var hist *historyCursor
	if e.History != nil {
		hist = e.History.cursor()
	}
	e.Dropped = 0
	if e.BracketedPaste {
		io.WriteString(e.Out, pasteOn)
		defer io.WriteString(e.Out, pasteOff)
	}
	e.refresh(s)
	for {
		k, r, err := e.readKey()
		if err != nil {
			if errors.Is(err, io.EOF) && len(s.buf) > 0 {
				// Input ended mid-line (a pipe): treat it as Enter.
				e.finish(s)
				return string(s.buf), nil
			}
			io.WriteString(e.Out, "\r\n")
			return string(s.buf), err
		}
		switch k {
		case keyRune:
			e.insert(s, r)
		case keyTab:
			// A real tab would make the column count unpredictable.
			e.insert(s, ' ', ' ', ' ', ' ')
		case keyNewline:
			e.insert(s, '\n')
		case keyPaste:
			// Errors (the input ended) show up again at the next key.
			e.insert(s, e.readPaste()...)
		case keyEnter:
			e.finish(s)
			return string(s.buf), nil
		case keyInterrupt:
			s.pos = len(s.buf)
			e.refresh(s)
			io.WriteString(e.Out, "^C\r\n")
			return string(s.buf), ErrInterrupted
		case keyEOF:
			if len(s.buf) == 0 {
				io.WriteString(e.Out, "\r\n")
				return "", io.EOF
			}
			s.deleteForward() // Ctrl-D mid-line deletes, as in bash
		case keyBackspace:
			if s.pos > 0 {
				s.buf = append(s.buf[:s.pos-1], s.buf[s.pos:]...)
				s.pos--
			}
		case keyDelete:
			s.deleteForward()
		case keyLeft:
			if s.pos > 0 {
				s.pos--
			}
		case keyRight:
			if s.pos < len(s.buf) {
				s.pos++
			}
		case keyHome:
			s.pos = 0
		case keyEnd:
			s.pos = len(s.buf)
		case keyWordLeft:
			s.pos = wordStart(s.buf, s.pos)
		case keyWordRight:
			s.pos = wordEnd(s.buf, s.pos)
		case keyDeleteWordBack:
			i := wordStart(s.buf, s.pos)
			s.buf = append(s.buf[:i], s.buf[s.pos:]...)
			s.pos = i
		case keyDeleteWordForward:
			j := wordEnd(s.buf, s.pos)
			s.buf = append(s.buf[:s.pos], s.buf[j:]...)
		case keyKillToStart:
			s.buf = append([]rune{}, s.buf[s.pos:]...)
			s.pos = 0
		case keyKillToEnd:
			s.buf = s.buf[:s.pos]
		case keyTranspose:
			if s.pos > 0 && len(s.buf) > 1 {
				if s.pos == len(s.buf) {
					s.pos--
				}
				s.buf[s.pos-1], s.buf[s.pos] = s.buf[s.pos], s.buf[s.pos-1]
				s.pos++
			}
		case keyUp, keyDown:
			if hist == nil {
				continue
			}
			var line string
			var ok bool
			if k == keyUp {
				line, ok = hist.prev(string(s.buf))
			} else {
				line, ok = hist.next(string(s.buf))
			}
			if ok {
				s.buf = []rune(line)
				s.pos = len(s.buf)
				s.scroll = 0
			}
		case keyClearScreen:
			io.WriteString(e.Out, "\x1b[H\x1b[2J")
		default:
			continue
		}
		if e.In.Buffered() == 0 {
			// Redraw only once the keys that arrived together (a paste, or
			// a fast typist on a slow machine) are all handled.
			e.refresh(s)
		}
	}
}

// insert puts rs in at the cursor, as far as MaxLine allows.
func (e *Editor) insert(s *state, rs ...rune) {
	if room := MaxLine - len(s.buf); len(rs) > room {
		e.Dropped += len(rs) - room
		rs = rs[:room]
	}
	n := len(rs)
	if n == 0 {
		return
	}
	s.buf = append(s.buf, rs...)
	if s.pos < len(s.buf)-n {
		copy(s.buf[s.pos+n:], s.buf[s.pos:])
		copy(s.buf[s.pos:], rs)
	}
	s.pos += n
}

// readPaste reads pasted text up to the terminal's end-of-paste mark. Line
// ends become "\n" (terminals send "\r"), tabs are kept, and other control
// characters and escape sequences are dropped, so pasted text can't act as
// key presses. Ctrl-C ends the paste and then works as usual, in case a
// terminal never sends the mark.
func (e *Editor) readPaste() []rune {
	var out []rune
	add := func(r rune) {
		if len(out) <= MaxLine {
			out = append(out, r)
		} else {
			e.Dropped++
		}
	}
	for {
		b, err := e.In.ReadByte()
		if err != nil {
			return out
		}
		switch {
		case b == 3:
			e.In.UnreadByte()
			return out
		case b == 27:
			if !e.pasteEscape() {
				return out
			}
		case b == '\r':
			// The buffer may end between "\r" and "\n"; the paste isn't over
			// yet, so waiting for the next byte is safe.
			if nb, _ := e.In.Peek(1); len(nb) == 1 && nb[0] == '\n' {
				e.In.ReadByte()
			}
			add('\n')
		case b == '\n' || b == '\t':
			add(rune(b))
		case b < 32 || b == 127:
		case b < utf8.RuneSelf:
			add(rune(b))
		default:
			if r, ok := e.readUTF8(b); ok && !unicode.IsControl(r) {
				add(r)
			}
		}
	}
}

// pasteEscape handles an ESC inside pasted text: it reads a control sequence
// to its end and reports false if that was the end-of-paste mark.
func (e *Editor) pasteEscape() (more bool) {
	nb, err := e.In.Peek(1)
	if err != nil || nb[0] != '[' {
		return true // a lone ESC: drop it, keep what follows
	}
	seq := []byte{27}
	for i := 0; i < 16; i++ {
		c, err := e.In.ReadByte()
		if err != nil {
			return false
		}
		seq = append(seq, c)
		if i > 0 && c >= 0x40 && c <= 0x7e {
			break
		}
	}
	return string(seq) != pasteEnd
}

func (s *state) deleteForward() {
	if s.pos < len(s.buf) {
		s.buf = append(s.buf[:s.pos], s.buf[s.pos+1:]...)
	}
}

func (e *Editor) width() int {
	if e.Width != nil {
		if w := e.Width(); w >= 10 {
			return w
		}
	}
	return 80
}

// refresh redraws the prompt and the visible part of the line, and puts the
// cursor in place. The line scrolls sideways to keep the cursor on screen;
// the last column stays empty so the terminal never wraps.
func (e *Editor) refresh(s *state) {
	avail := e.width() - s.pw - 1
	if avail < 1 {
		avail = 1
	}
	if s.pos < s.scroll {
		s.scroll = s.pos
	}
	if runesWidth(s.buf[s.scroll:s.pos]) > avail {
		// Scroll just far enough that the cursor is on screen.
		i, w := s.pos, 0
		for i > 0 && w+RuneWidth(s.buf[i-1]) <= avail {
			w += RuneWidth(s.buf[i-1])
			i--
		}
		s.scroll = i
	}
	// Show as much as fits from scroll on.
	end, w := s.scroll, 0
	for end < len(s.buf) {
		rw := RuneWidth(s.buf[end])
		if w+rw > avail {
			break
		}
		w += rw
		end++
	}
	var b strings.Builder
	b.WriteString("\r")
	b.WriteString(s.prompt)
	for _, r := range s.buf[s.scroll:end] {
		b.WriteRune(shown(r))
	}
	b.WriteString("\x1b[K\r")
	if col := s.pw + runesWidth(s.buf[s.scroll:s.pos]); col > 0 {
		b.WriteString("\x1b[")
		b.WriteString(strconv.Itoa(col))
		b.WriteString("C")
	}
	io.WriteString(e.Out, b.String())
}

// shown is the one-column stand-in for a character that would move the
// cursor: a paragraph mark for a line break, a space for a tab.
func shown(r rune) rune {
	switch r {
	case '\n':
		return NewlineMark
	case '\t':
		return ' '
	}
	return r
}

// finish redraws the whole line, letting the terminal wrap it, so what was
// sent stays readable on screen, then moves to the next line. Entries of
// several lines are shown as such, up to maxEcho lines.
func (e *Editor) finish(s *state) {
	lines := strings.Split(strings.TrimRight(string(s.buf), "\n"), "\n")
	more := 0
	if len(lines) > maxEcho+1 { // never "1 more line": just show it
		more = len(lines) - maxEcho
		lines = lines[:maxEcho]
	}
	var b strings.Builder
	b.WriteString("\r" + s.prompt)
	b.WriteString(strings.Join(lines, "\x1b[K\r\n"))
	b.WriteString("\x1b[K\r\n")
	if more > 0 {
		b.WriteString("... (" + strconv.Itoa(more) + " more lines)\r\n")
	}
	io.WriteString(e.Out, b.String())
}

// readKey reads and decodes one key press.
func (e *Editor) readKey() (key, rune, error) {
	for {
		b, err := e.In.ReadByte()
		if err != nil {
			return keyNone, 0, err
		}
		switch b {
		case '\r', '\n':
			if b == '\r' {
				// Some terminals send "\r\n" for Enter; swallow the "\n".
				if e.In.Buffered() > 0 {
					if nb, _ := e.In.Peek(1); len(nb) == 1 && nb[0] == '\n' {
						e.In.ReadByte()
					}
				}
			}
			return keyEnter, 0, nil
		case 1:
			return keyHome, 0, nil // Ctrl-A
		case 2:
			return keyLeft, 0, nil // Ctrl-B
		case 3:
			return keyInterrupt, 0, nil // Ctrl-C
		case 4:
			return keyEOF, 0, nil // Ctrl-D
		case 5:
			return keyEnd, 0, nil // Ctrl-E
		case 6:
			return keyRight, 0, nil // Ctrl-F
		case 8, 127:
			return keyBackspace, 0, nil // Ctrl-H, Backspace
		case 9:
			return keyTab, 0, nil
		case 11:
			return keyKillToEnd, 0, nil // Ctrl-K
		case 12:
			return keyClearScreen, 0, nil // Ctrl-L
		case 14:
			return keyDown, 0, nil // Ctrl-N
		case 16:
			return keyUp, 0, nil // Ctrl-P
		case 20:
			return keyTranspose, 0, nil // Ctrl-T
		case 21:
			return keyKillToStart, 0, nil // Ctrl-U
		case 23:
			return keyDeleteWordBack, 0, nil // Ctrl-W
		case 27:
			if k := e.readEscape(); k != keyNone {
				return k, 0, nil
			}
			continue
		}
		if b < 32 {
			continue // other control keys do nothing
		}
		if b < utf8.RuneSelf {
			return keyRune, rune(b), nil
		}
		r, ok := e.readUTF8(b)
		if !ok || !unicode.IsPrint(r) && !unicode.Is(unicode.Mn, r) {
			continue
		}
		return keyRune, r, nil
	}
}

// readUTF8 completes a multi-byte UTF-8 character whose first byte is b.
func (e *Editor) readUTF8(b byte) (rune, bool) {
	n := 0
	switch {
	case b&0xE0 == 0xC0:
		n = 2
	case b&0xF0 == 0xE0:
		n = 3
	case b&0xF8 == 0xF0:
		n = 4
	default:
		return 0, false
	}
	p := []byte{b}
	for len(p) < n {
		nb, err := e.In.Peek(1)
		if err != nil || len(nb) == 0 || nb[0]&0xC0 != 0x80 {
			return 0, false // broken sequence: drop it, keep the next byte
		}
		e.In.ReadByte()
		p = append(p, nb[0])
	}
	r, size := utf8.DecodeRune(p)
	if r == utf8.RuneError && size <= 1 {
		return 0, false
	}
	return r, true
}

// readEscape decodes the rest of an escape sequence (after ESC). Unknown
// sequences are read to their end and ignored.
func (e *Editor) readEscape() key {
	b, err := e.In.ReadByte()
	if err != nil {
		return keyNone
	}
	switch b {
	case '[':
		return e.readCSI()
	case 'O': // SS3: Home/End and arrows in "application" mode
		c, err := e.In.ReadByte()
		if err != nil {
			return keyNone
		}
		return ss3Key(c)
	case 'b', 'B':
		return keyWordLeft // Alt-B
	case 'f', 'F':
		return keyWordRight // Alt-F
	case 'd', 'D':
		return keyDeleteWordForward // Alt-D
	case 127, 8:
		return keyDeleteWordBack // Alt-Backspace
	case '\r', '\n':
		return keyNewline // Alt-Enter
	}
	return keyNone
}

func ss3Key(c byte) key {
	switch c {
	case 'A':
		return keyUp
	case 'B':
		return keyDown
	case 'C':
		return keyRight
	case 'D':
		return keyLeft
	case 'H':
		return keyHome
	case 'F':
		return keyEnd
	}
	return keyNone
}

// readCSI decodes "ESC [ params final". Parameters are digits and ';'.
func (e *Editor) readCSI() key {
	var params []byte
	for i := 0; i < 16; i++ {
		c, err := e.In.ReadByte()
		if err != nil {
			return keyNone
		}
		if c >= 0x40 && c <= 0x7e {
			return csiKey(string(params), c)
		}
		params = append(params, c)
	}
	return keyNone // too long to be a key; ignore
}

func csiKey(params string, final byte) key {
	// Modifiers come as a second parameter: "1;5C" is Ctrl-Right.
	mod := ""
	if i := strings.IndexByte(params, ';'); i >= 0 {
		params, mod = params[:i], params[i+1:]
	}
	ctrlOrAlt := mod == "3" || mod == "5" || mod == "9"
	switch final {
	case 'A':
		return keyUp
	case 'B':
		return keyDown
	case 'C':
		if ctrlOrAlt {
			return keyWordRight
		}
		return keyRight
	case 'D':
		if ctrlOrAlt {
			return keyWordLeft
		}
		return keyLeft
	case 'H':
		return keyHome
	case 'F':
		return keyEnd
	case '~':
		switch params {
		case "200":
			return keyPaste
		case "1", "7":
			return keyHome
		case "4", "8":
			return keyEnd
		case "3":
			if ctrlOrAlt {
				return keyDeleteWordForward
			}
			return keyDelete
		}
	}
	return keyNone
}

// isWordRune reports whether r is part of a word for word moves.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '_'
}

// wordStart returns where the word before pos begins (skipping spaces and
// punctuation first), as Ctrl-W and Alt-B do.
func wordStart(buf []rune, pos int) int {
	i := pos
	for i > 0 && !isWordRune(buf[i-1]) {
		i--
	}
	for i > 0 && isWordRune(buf[i-1]) {
		i--
	}
	return i
}

// wordEnd returns where the word after pos ends, as Alt-F and Alt-D do.
func wordEnd(buf []rune, pos int) int {
	i := pos
	for i < len(buf) && !isWordRune(buf[i]) {
		i++
	}
	for i < len(buf) && isWordRune(buf[i]) {
		i++
	}
	return i
}
