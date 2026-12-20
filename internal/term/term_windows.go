package term

import "syscall"

// enableEchoInput is ENABLE_ECHO_INPUT from the Windows console API.
const enableEchoInput = 0x0004

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func setConsoleMode(h syscall.Handle, mode uint32) error {
	r, _, e := procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	if r == 0 {
		return e
	}
	return nil
}

func isTerminal(fd uintptr) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(fd), &mode) == nil
}

func echoOff(fd uintptr) (func(), error) {
	h := syscall.Handle(fd)
	var old uint32
	if err := syscall.GetConsoleMode(h, &old); err != nil {
		return nil, ErrNotTerminal
	}
	if err := setConsoleMode(h, old&^enableEchoInput); err != nil {
		return nil, err
	}
	return func() { _ = setConsoleMode(h, old) }, nil
}

// makeRaw isn't used on Windows: the console's own line input already has
// arrow-key editing and history (Up/Down, F7), and it works on Windows 7,
// where escape-sequence input doesn't exist.
func makeRaw(fd uintptr) (func(), error) { return nil, ErrUnsupported }

func width(fd uintptr) int { return 0 }
