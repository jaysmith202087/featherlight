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
