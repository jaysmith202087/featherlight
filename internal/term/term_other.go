//go:build !linux && !darwin && !windows

package term

func isTerminal(fd uintptr) bool { return false }

func echoOff(fd uintptr) (func(), error) { return nil, ErrUnsupported }
