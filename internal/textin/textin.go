// Package textin turns text that people pipe or paste into Featherlight into
// UTF-8, whatever their old system saved it as.
//
// Text from old Windows machines often isn't UTF-8: Notepad on Windows 7
// saves "ANSI" (Windows-1252 in Western Europe and the Americas) by default,
// and PowerShell 5 writes UTF-16 files. Claude needs UTF-8, so Decode
// recognises UTF-8 and UTF-16 by their byte-order marks, keeps valid UTF-8,
// and reads anything else in the system's legacy code page: the Windows
// "ANSI" code page on Windows, Windows-1252 elsewhere.
package textin

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf16"
	"unicode/utf8"
)

// Encoding names what Decode found.
type Encoding string

// Encodings Decode can report.
const (
	UTF8    Encoding = "UTF-8"
	UTF16LE Encoding = "UTF-16 (little-endian)"
	UTF16BE Encoding = "UTF-16 (big-endian)"
)

// ErrBinary is returned for data that doesn't look like text at all (it
// contains NUL bytes, as images, programs and archives do).
var ErrBinary = errors.New("this isn't text (it looks like a binary file such as a picture, program or archive)")

var (
	bomUTF8    = []byte{0xEF, 0xBB, 0xBF}
	bomUTF16LE = []byte{0xFF, 0xFE}
	bomUTF16BE = []byte{0xFE, 0xFF}
)

// Decode returns b as UTF-8 text without a byte-order mark, and the encoding
// it was read as: UTF-8, UTF-16 (with a byte-order mark), or the legacy code
// page (named by LegacyName). It fails with ErrBinary for data with NUL
// bytes outside UTF-16.
func Decode(b []byte) (string, Encoding, error) {
	return decode(b, decodeLegacy, LegacyName())
}

// LegacyName names the code page Decode falls back to, such as
// "Windows-1252".
func LegacyName() string { return legacyName() }

func decode(b []byte, legacy func([]byte) (string, bool), legacyName string) (string, Encoding, error) {
	switch {
	case bytes.HasPrefix(b, bomUTF8):
		b = b[len(bomUTF8):]
		if !utf8.Valid(b) {
			// A UTF-8 mark on broken UTF-8: keep what can be read.
			return string(bytes.ToValidUTF8(b, []byte("\uFFFD"))), UTF8, checkText(b)
		}
		return string(b), UTF8, checkText(b)
	case bytes.HasPrefix(b, bomUTF16LE):
		return decodeUTF16(b[2:], false), UTF16LE, nil
	case bytes.HasPrefix(b, bomUTF16BE):
		return decodeUTF16(b[2:], true), UTF16BE, nil
	}
	if err := checkText(b); err != nil {
		return "", "", err
	}
	if utf8.Valid(b) {
		return string(b), UTF8, nil
	}
	if s, ok := legacy(b); ok {
		return s, Encoding(legacyName), nil
	}
	s, _ := decodeWindows1252(b)
	return s, "Windows-1252", nil
}

func checkText(b []byte) error {
	if bytes.IndexByte(b, 0) >= 0 {
		return ErrBinary
	}
	return nil
}

func decodeUTF16(b []byte, bigEndian bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
		}
	}
	return string(utf16.Decode(u)) // unpaired surrogates become U+FFFD
}

// cp1252 maps bytes 0x80-0x9F of Windows-1252; the rest of the upper half
// is the same as Latin-1. Zero marks the five unassigned bytes.
var cp1252 = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// decodeWindows1252 converts Windows-1252 to UTF-8. The five unassigned
// bytes become U+FFFD and make ok false.
func decodeWindows1252(b []byte) (s string, ok bool) {
	ok = true
	out := make([]rune, 0, len(b))
	for _, c := range b {
		switch {
		case c < 0x80 || c >= 0xA0:
			out = append(out, rune(c))
		case cp1252[c-0x80] != 0:
			out = append(out, cp1252[c-0x80])
		default:
			out = append(out, utf8.RuneError)
			ok = false
		}
	}
	return string(out), ok
}

// NewReader returns a reader that yields r's text as UTF-8: a UTF-8
// byte-order mark at the start is dropped and UTF-16 (recognised by its
// byte-order mark, as PowerShell 5 writes it) is converted as it is read.
// Anything else passes through unchanged; lines that turn out not to be
// UTF-8 can then be given to Decode one by one.
func NewReader(r io.Reader) io.Reader {
	return &bomReader{r: r}
}

type bomReader struct {
	r       io.Reader
	started bool
	head    []byte // bytes read while looking for a byte-order mark
	utf16   bool
	big     bool
	odd     []byte // an odd byte or an unpaired high surrogate held back
	pending []byte // converted text not yet returned
	err     error
}

func (b *bomReader) Read(p []byte) (int, error) {
	if !b.started {
		b.started = true
		buf := make([]byte, 3)
		n, err := io.ReadAtLeast(b.r, buf, 3)
		b.head = buf[:n]
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			b.err = err
		} else if err != nil {
			b.err = io.EOF
		}
		switch {
		case bytes.HasPrefix(b.head, bomUTF8):
			b.head = b.head[3:]
		case bytes.HasPrefix(b.head, bomUTF16LE), bytes.HasPrefix(b.head, bomUTF16BE):
			b.utf16, b.big = true, b.head[0] == 0xFE
			b.odd = append([]byte(nil), b.head[2:]...)
			b.head = nil
		}
	}
	if len(b.head) > 0 {
		n := copy(p, b.head)
		b.head = b.head[n:]
		return n, nil
	}
	if !b.utf16 {
		if b.err != nil {
			return 0, b.err
		}
		return b.r.Read(p)
	}
	for len(b.pending) == 0 {
		if b.err != nil {
			if len(b.odd) >= 2 {
				// A lone high surrogate at the end.
				b.pending = []byte(string(utf8.RuneError))
				b.odd = nil
				break
			}
			return 0, b.err
		}
		buf := make([]byte, 4096)
		n, err := b.r.Read(buf)
		if err != nil {
			b.err = err
		}
		data := append(b.odd, buf[:n]...)
		b.odd = nil
		var units []uint16
		i := 0
		for ; i+1 < len(data); i += 2 {
			if b.big {
				units = append(units, uint16(data[i])<<8|uint16(data[i+1]))
			} else {
				units = append(units, uint16(data[i+1])<<8|uint16(data[i]))
			}
		}
		rest := data[i:]
		// Hold back a trailing high surrogate until its pair arrives.
		if k := len(units); k > 0 && units[k-1] >= 0xD800 && units[k-1] < 0xDC00 && b.err == nil {
			hi := units[k-1]
			units = units[:k-1]
			if b.big {
				rest = append([]byte{byte(hi >> 8), byte(hi)}, rest...)
			} else {
				rest = append([]byte{byte(hi), byte(hi >> 8)}, rest...)
			}
		}
		b.odd = append([]byte(nil), rest...)
		b.pending = []byte(string(utf16.Decode(units)))
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}
