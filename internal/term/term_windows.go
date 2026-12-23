package term

import (
	"os"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Console API constants (wincon.h, winnls.h, wingdi.h).
const (
	enableEchoInput                 = 0x0004 // input mode
	enableVirtualTerminalProcessing = 0x0004 // output mode; Windows 10 1511 and later
	wcNoBestFitChars                = 0x0400
	tmpfTrueType                    = 0x04
	cpUTF8                          = 65001
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procGetCurrentConsoleFontEx    = kernel32.NewProc("GetCurrentConsoleFontEx")
	procGetConsoleOutputCP         = kernel32.NewProc("GetConsoleOutputCP")
	procWideCharToMultiByte        = kernel32.NewProc("WideCharToMultiByte")
	procFillConsoleOutputCharacter = kernel32.NewProc("FillConsoleOutputCharacterW")
	procFillConsoleOutputAttribute = kernel32.NewProc("FillConsoleOutputAttribute")
	procSetConsoleCursorPosition   = kernel32.NewProc("SetConsoleCursorPosition")
)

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

type coord struct{ X, Y int16 }

type smallRect struct{ Left, Top, Right, Bottom int16 }

type consoleScreenBufferInfo struct {
	Size              coord
	CursorPosition    coord
	Attributes        uint16
	Window            smallRect
	MaximumWindowSize coord
}

// width is the width of the console window (not of its buffer, which on
// Windows 7 is often wider than the window and scrolls sideways).
func width(fd uintptr) int {
	var info consoleScreenBufferInfo
	r, _, _ := procGetConsoleScreenBufferInfo.Call(fd, uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 0
	}
	w := int(info.Window.Right) - int(info.Window.Left) + 1
	if w <= 0 {
		return 0
	}
	return w
}

// enableANSI turns on escape-sequence processing for console output. It
// exists from Windows 10 version 1511; on Windows 7 and 8 SetConsoleMode
// refuses the flag, and Featherlight prints plain text.
func enableANSI(fd uintptr) (func(), error) {
	h := syscall.Handle(fd)
	var old uint32
	if err := syscall.GetConsoleMode(h, &old); err != nil {
		return nil, ErrNotTerminal
	}
	if old&enableVirtualTerminalProcessing != 0 {
		return func() {}, nil
	}
	if err := setConsoleMode(h, old|enableVirtualTerminalProcessing); err != nil {
		return nil, ErrUnsupported
	}
	// Some consoles accept the flag without keeping it; check.
	var now uint32
	if err := syscall.GetConsoleMode(h, &now); err != nil || now&enableVirtualTerminalProcessing == 0 {
		_ = setConsoleMode(h, old)
		return nil, ErrUnsupported
	}
	return func() { _ = setConsoleMode(h, old) }, nil
}

type consoleFontInfoEx struct {
	Size       uint32
	Font       uint32
	FontSize   coord
	FontFamily uint32
	FontWeight uint32
	FaceName   [32]uint16
}

// canShow reports which characters the console can draw.
//
// The classic console (conhost) draws one UTF-16 unit per cell, so it can't
// draw characters outside the Basic Multilingual Plane (most emoji) with any
// font. With a raster font ("Terminal", the Windows 7 default for cmd.exe) it
// can only draw what the console's output code page has, for example
// code page 437 or 850.
func canShow(fd uintptr) func(rune) bool {
	h := syscall.Handle(fd)
	var mode uint32
	if syscall.GetConsoleMode(h, &mode) != nil {
		return nil
	}
	bmp := func(r rune) bool { return r <= 0xFFFF }
	fi := consoleFontInfoEx{}
	fi.Size = uint32(unsafe.Sizeof(fi))
	if procGetCurrentConsoleFontEx.Find() != nil {
		return bmp
	}
	if r, _, _ := procGetCurrentConsoleFontEx.Call(fd, 0, uintptr(unsafe.Pointer(&fi))); r == 0 {
		return bmp
	}
	if fi.FontFamily&tmpfTrueType != 0 {
		return bmp
	}
	cp, _, _ := procGetConsoleOutputCP.Call()
	if cp == 0 || cp == cpUTF8 {
		return bmp
	}
	return codePageChecker(uint32(cp))
}

// codePageChecker returns a function that reports whether a character has
// an exact (not "best fit") equivalent in code page cp.
func codePageChecker(cp uint32) func(rune) bool {
	var mu sync.Mutex
	cache := map[rune]bool{}
	return func(r rune) bool {
		if r < 0x80 {
			return true
		}
		if r > 0xFFFF {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		if ok, seen := cache[r]; seen {
			return ok
		}
		ok := inCodePage(cp, r)
		cache[r] = ok
		return ok
	}
}

func inCodePage(cp uint32, r rune) bool {
	u := utf16.Encode([]rune{r})
	var out [8]byte
	for _, flags := range []uintptr{wcNoBestFitChars, 0} {
		var usedDefault int32
		n, _, _ := procWideCharToMultiByte.Call(uintptr(cp), flags,
			uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)),
			uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)),
			0, uintptr(unsafe.Pointer(&usedDefault)))
		if n > 0 {
			return usedDefault == 0
		}
	}
	return false
}

// clearScreen blanks the whole console buffer with the current colors and
// moves the cursor to the top left, as "cls" does. It uses only calls that
// exist on Windows 7. COORD is passed by value, packed into one uintptr
// (X in the low 16 bits, Y in the high 16 bits).
func clearScreen(f *os.File) error {
	fd := f.Fd()
	var info consoleScreenBufferInfo
	if r, _, e := procGetConsoleScreenBufferInfo.Call(fd, uintptr(unsafe.Pointer(&info))); r == 0 {
		return e
	}
	cells := uint32(info.Size.X) * uint32(info.Size.Y)
	var written uint32
	if r, _, e := procFillConsoleOutputCharacter.Call(fd, uintptr(' '), uintptr(cells), 0, uintptr(unsafe.Pointer(&written))); r == 0 {
		return e
	}
	if r, _, e := procFillConsoleOutputAttribute.Call(fd, uintptr(info.Attributes), uintptr(cells), 0, uintptr(unsafe.Pointer(&written))); r == 0 {
		return e
	}
	if r, _, e := procSetConsoleCursorPosition.Call(fd, 0); r == 0 {
		return e
	}
	return nil
}
