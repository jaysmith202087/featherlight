package textin

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

func noLegacy([]byte) (string, bool) { return "", false }

func TestDecode(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
		enc  Encoding
	}{
		{"ascii", []byte("hello\n"), "hello\n", UTF8},
		{"utf8", []byte("caf\xc3\xa9 \xe2\x80\x94 \xf0\x9f\x91\x8b"), "café — 👋", UTF8},
		{"utf8 bom", []byte("\xef\xbb\xbfhi"), "hi", UTF8},
		{"utf16le bom", []byte("\xff\xfeh\x00\xe9\x00\n\x00"), "hé\n", UTF16LE},
		{"utf16be bom", []byte("\xfe\xff\x00h\x00\xe9"), "hé", UTF16BE},
		{"utf16le surrogate pair", []byte("\xff\xfe\x3d\xd8\x4b\xdc"), "👋", UTF16LE},
		{"utf16le odd byte dropped", []byte("\xff\xfea\x00b"), "a", UTF16LE},
		{"utf16le lone surrogate", []byte("\xff\xfe\x3d\xd8a\x00"), "\uFFFDa", UTF16LE},
		{"empty", nil, "", UTF8},
		{"bom only", []byte("\xef\xbb\xbf"), "", UTF8},
		// Notepad "ANSI": "café – “quoted” …" in Windows-1252.
		{"windows-1252", []byte("caf\xe9 \x96 \x93quoted\x94 \x85 \x80"), "café – “quoted” … €", "Windows-1252"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, enc, err := decode(c.in, noLegacy, "test page")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want || enc != c.enc {
				t.Errorf("decode(%q) = %q, %q; want %q, %q", c.in, got, enc, c.want, c.enc)
			}
		})
	}
}

func TestDecodeUsesSystemCodePage(t *testing.T) {
	legacy := func(b []byte) (string, bool) { return "from code page: " + string(rune(b[0])), true }
	got, enc, err := decode([]byte{0xe9}, legacy, "Windows-1251")
	if err != nil || got != "from code page: é" || enc != "Windows-1251" {
		t.Errorf("got %q %q %v", got, enc, err)
	}
	// Valid UTF-8 never goes to the code page.
	got, enc, _ = decode([]byte("é"), legacy, "Windows-1251")
	if got != "é" || enc != UTF8 {
		t.Errorf("UTF-8 sent to the code page: %q %q", got, enc)
	}
}

func TestDecodeRejectsBinary(t *testing.T) {
	for _, in := range [][]byte{
		[]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
		[]byte("MZ\x90\x00\x03\x00"),
		[]byte("\xef\xbb\xbfa\x00b"),
	} {
		if _, _, err := decode(in, noLegacy, "x"); !errors.Is(err, ErrBinary) {
			t.Errorf("decode(%q) err = %v; want ErrBinary", in, err)
		}
	}
}

func TestWindows1252AllBytes(t *testing.T) {
	var b []byte
	for i := 1; i < 256; i++ {
		b = append(b, byte(i))
	}
	s, ok := decodeWindows1252(b)
	if ok {
		t.Error("unassigned bytes not reported")
	}
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) != 255 {
		t.Errorf("got %d runes, valid %v", utf8.RuneCountInString(s), utf8.ValidString(s))
	}
	if strings.Count(s, "\uFFFD") != 5 {
		t.Errorf("want 5 replacement characters, got %d", strings.Count(s, "\uFFFD"))
	}
	if r, _ := decodeWindows1252([]byte{0x99, 0xA0, 0xFF}); r != "™\u00a0ÿ" {
		t.Errorf("got %q", r)
	}
}

func TestPublicDecode(t *testing.T) {
	s, enc, err := Decode([]byte("plain"))
	if err != nil || s != "plain" || enc != UTF8 {
		t.Errorf("Decode = %q %q %v", s, enc, err)
	}
	if LegacyName() == "" {
		t.Error("LegacyName is empty")
	}
}

// oneByte returns one byte per Read, to test chunk boundaries.
type oneByte struct{ b []byte }

func (o *oneByte) Read(p []byte) (int, error) {
	if len(o.b) == 0 {
		return 0, io.EOF
	}
	p[0] = o.b[0]
	o.b = o.b[1:]
	return 1, nil
}

func TestNewReader(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"plain", []byte("one\ntwo\n"), "one\ntwo\n"},
		{"short", []byte("a"), "a"},
		{"empty", nil, ""},
		{"utf8 bom", []byte("\xef\xbb\xbfhi\n"), "hi\n"},
		{"not utf8 passes through", []byte("caf\xe9\n"), "caf\xe9\n"},
		{"utf16le", []byte("\xff\xfeo\x00k\x00\n\x00\x3d\xd8\x4b\xdc\n\x00"), "ok\n👋\n"},
		{"utf16be", []byte("\xfe\xff\x00h\x00\xe9\x00\n"), "hé\n"},
		{"utf16le bom only", []byte("\xff\xfe"), ""},
		{"utf16le dangling surrogate", []byte("\xff\xfea\x00\x3d\xd8"), "a\uFFFD"},
	}
	for _, c := range cases {
		for _, chunked := range []bool{false, true} {
			var r io.Reader = bytes.NewReader(c.in)
			if chunked {
				r = &oneByte{append([]byte(nil), c.in...)}
			}
			got, err := io.ReadAll(NewReader(r))
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if string(got) != c.want {
				t.Errorf("%s (chunked %v): got %q, want %q", c.name, chunked, got, c.want)
			}
		}
	}
}
