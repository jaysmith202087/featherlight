//go:build linux || darwin

package term

import (
	"syscall"
	"unsafe"
)

func getTermios(fd uintptr) (*syscall.Termios, error) {
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlGet, uintptr(unsafe.Pointer(&t))); e != 0 {
		return nil, e
	}
	return &t, nil
}

func setTermios(fd uintptr, t *syscall.Termios) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlSet, uintptr(unsafe.Pointer(t))); e != 0 {
		return e
	}
	return nil
}

func isTerminal(fd uintptr) bool {
	_, err := getTermios(fd)
	return err == nil
}

func echoOff(fd uintptr) (func(), error) {
	old, err := getTermios(fd)
	if err != nil {
		return nil, ErrNotTerminal
	}
	t := *old
	// Hide typed characters but keep line editing (Backspace) and keep
	// showing the Enter key's newline so the cursor moves on.
	t.Lflag &^= syscall.ECHO
	t.Lflag |= syscall.ICANON | syscall.ECHONL
	if err := setTermios(fd, &t); err != nil {
		return nil, err
	}
	return func() { _ = setTermios(fd, old) }, nil
}
