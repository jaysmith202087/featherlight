// Package term turns terminal echo off and on, so Featherlight can ask for an
// API key without showing it on screen.
//
// It uses only the standard library: ioctl calls on Linux and macOS and the
// console API on Windows (which works on Windows 7). On other systems echo
// can't be turned off and the key is read with echo on, after a warning.
package term

import (
	"errors"
	"os"
)

// ansiClear moves the cursor home and clears the screen.
const ansiClear = "\x1b[H\x1b[2J"

// ErrNotTerminal is returned by EchoOff when the file isn't a terminal or
// console, for example when input comes from a pipe or a file.
var ErrNotTerminal = errors.New("not a terminal")

// ErrUnsupported is returned by EchoOff on systems where Featherlight can't
// turn echo off.
var ErrUnsupported = errors.New("hiding typed text is not supported on this system")

// IsTerminal reports whether f is an interactive terminal or console.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	return isTerminal(f.Fd())
}

// EchoOff stops f from echoing what is typed and returns a function that puts
// the previous settings back. The restore function is safe to call more than
// once. It returns ErrNotTerminal if f isn't a terminal and ErrUnsupported if
// echo can't be changed on this system.
func EchoOff(f *os.File) (restore func(), err error) {
	if f == nil {
		return nil, ErrNotTerminal
	}
	undo, err := echoOff(f.Fd())
	if err != nil {
		return nil, err
	}
	done := false
	return func() {
		if !done {
			done = true
			undo()
		}
	}, nil
}

// MakeRaw puts f into raw mode for a line editor: keys arrive one at a time
// and unechoed, and Ctrl-C arrives as a byte instead of a signal. Output
// processing is kept, so "\n" still starts a new line. It returns a function
// that puts the previous settings back; that function is safe to call more
// than once. It returns ErrNotTerminal if f isn't a terminal and
// ErrUnsupported where raw mode isn't available (Windows, where Featherlight
// uses the console's own line editing instead).
func MakeRaw(f *os.File) (restore func(), err error) {
	if f == nil {
		return nil, ErrNotTerminal
	}
	undo, err := makeRaw(f.Fd())
	if err != nil {
		return nil, err
	}
	done := false
	return func() {
		if !done {
			done = true
			undo()
		}
	}, nil
}

// Width returns the terminal's width in columns, or 0 if it can't be found
// (not a terminal, or an unsupported system).
func Width(f *os.File) int {
	if f == nil {
		return 0
	}
	return width(f.Fd())
}

// EnableANSI makes f act on ANSI escape sequences (used for colors) and
// returns a function that undoes the change. Terminals on Linux and macOS
// always do, so nothing changes there. On Windows 10 and later it turns on
// the console's escape-sequence processing; on Windows 7 and 8, whose
// console can't do this, it returns ErrUnsupported and Featherlight prints
// plain text. It returns ErrNotTerminal if f isn't a terminal.
func EnableANSI(f *os.File) (restore func(), err error) {
	if f == nil {
		return nil, ErrNotTerminal
	}
	return enableANSI(f.Fd())
}

// CanShow returns a function reporting whether the terminal f can draw a
// character, or nil if it is assumed to draw every character (terminals on
// Linux and macOS). On Windows, the classic console can't draw characters
// beyond the Basic Multilingual Plane (most emoji), and with a raster font
// (the Windows 7 default) only those in the console's code page.
func CanShow(f *os.File) func(rune) bool {
	if f == nil {
		return nil
	}
	return canShow(f.Fd())
}

// Clear clears the terminal f and puts the cursor at the top left, like the
// "clear" and "cls" commands. Linux and macOS terminals get the ANSI
// sequence; on Windows the console API is used, which also works on
// Windows 7. It returns ErrNotTerminal if f isn't a terminal (nothing is
// written then, so a pipe or file never gets escape codes).
func Clear(f *os.File) error {
	if f == nil || !IsTerminal(f) {
		return ErrNotTerminal
	}
	return clearScreen(f)
}
