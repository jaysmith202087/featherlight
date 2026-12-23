//go:build linux || darwin

package term

import (
	"os"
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

func makeRaw(fd uintptr) (func(), error) {
	old, err := getTermios(fd)
	if err != nil {
		return nil, ErrNotTerminal
	}
	t := *old
	t.Iflag &^= syscall.ICRNL | syscall.IXON | syscall.BRKINT | syscall.INPCK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag |= syscall.CS8
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	if err := setTermios(fd, &t); err != nil {
		return nil, err
	}
	return func() { _ = setTermios(fd, old) }, nil
}

type winsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

func width(fd uintptr) int {
	var ws winsize
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws))); e != 0 {
		return 0
	}
	return int(ws.Col)
}

func enableANSI(fd uintptr) (func(), error) {
	if !isTerminal(fd) {
		return nil, ErrNotTerminal
	}
	return func() {}, nil
}

func canShow(fd uintptr) func(rune) bool { return nil }

func clearScreen(f *os.File) error {
	_, err := f.WriteString(ansiClear)
	return err
}
