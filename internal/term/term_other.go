//go:build !linux && !darwin && !windows

package term

import "os"

func isTerminal(fd uintptr) bool { return false }

func echoOff(fd uintptr) (func(), error) { return nil, ErrUnsupported }

func makeRaw(fd uintptr) (func(), error) { return nil, ErrUnsupported }

func width(fd uintptr) int { return 0 }

func enableANSI(fd uintptr) (func(), error) { return nil, ErrUnsupported }

func canShow(fd uintptr) func(rune) bool { return nil }

func clearScreen(f *os.File) error { return ErrUnsupported }
