package textin

import (
	"fmt"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetACP              = kernel32.NewProc("GetACP")
	procMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
)

const (
	cpUTF8            = 65001
	mbErrInvalidChars = 0x08
)

func acp() uint32 {
	cp, _, _ := procGetACP.Call()
	return uint32(cp)
}

// decodeLegacy reads b in the Windows "ANSI" code page, which is what
// Notepad and most old programs save text in.
func decodeLegacy(b []byte) (string, bool) {
	cp := acp()
	if cp == 0 || cp == cpUTF8 || len(b) == 0 {
		return "", false
	}
	n, _, _ := procMultiByteToWideChar.Call(uintptr(cp), mbErrInvalidChars,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return "", false
	}
	u := make([]uint16, n)
	n, _, _ = procMultiByteToWideChar.Call(uintptr(cp), mbErrInvalidChars,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)),
		uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)))
	if n == 0 {
		return "", false
	}
	return string(utf16.Decode(u[:n])), true
}

func legacyName() string {
	switch cp := acp(); cp {
	case 0, cpUTF8:
		return "Windows-1252"
	case 874:
		return "Windows-874 (Thai)"
	case 932:
		return "Shift-JIS (Japanese)"
	case 936:
		return "GBK (Simplified Chinese)"
	case 949:
		return "Windows-949 (Korean)"
	case 950:
		return "Big5 (Traditional Chinese)"
	default:
		if cp >= 1250 && cp <= 1258 {
			return fmt.Sprintf("Windows-%d", cp)
		}
		return fmt.Sprintf("code page %d", cp)
	}
}
