package attach

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/textin"
)

func write(t *testing.T, name, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	cases := []struct {
		name, data, want string
		enc              textin.Encoding
		lines            int
	}{
		{"unix.txt", "one\ntwo\n", "one\ntwo\n", textin.UTF8, 2},
		{"dos.txt", "one\r\ntwo", "one\ntwo", textin.UTF8, 2},
		{"mac.txt", "one\rtwo\r", "one\ntwo\n", textin.UTF8, 2},
		{"bom.txt", "\xef\xbb\xbfcaf\u00e9", "caf\u00e9", textin.UTF8, 1},
		{"utf16.txt", "\xff\xfeh\x00i\x00\r\x00\n\x00", "hi\n", textin.UTF16LE, 1},
		{"color.log", "\x1b[31mred\x1b[0m\tx\n", "\x1b[31mred\x1b[0m\tx\n", textin.UTF8, 1},
	}
	for _, c := range cases {
		p := write(t, c.name, c.data)
		f, err := Load(p)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if f.Text != c.want || f.Encoding != c.enc || f.Lines() != c.lines || f.Name != c.name || f.Path != p {
			t.Errorf("%s: got %+v (%d lines)", c.name, f, f.Lines())
		}
	}
}

func TestLoadSizeLimit(t *testing.T) {
	if _, err := Load(write(t, "max.txt", strings.Repeat("a", MaxFile))); err != nil {
		t.Errorf("a file of exactly the limit was refused: %v", err)
	}
	_, err := Load(write(t, "big.txt", strings.Repeat("a", MaxFile+1)))
	if err == nil || !strings.Contains(err.Error(), "too large to attach (the limit is 256 KB)") {
		t.Errorf("one byte over: %v", err)
	}
}

func TestLoadRefuses(t *testing.T) {
	cases := []struct{ name, data, want string }{
		{"empty.txt", "", "is empty"},
		{"blank.txt", " \r\n\t", "is empty"},
		{"program.exe", "MZ\x00\x01", "binary file"},
		{"letter.docx", "PK\x03\x04\x00", "save it as plain text"},
		{"scan.pdf", "%PDF-1.4\nplain-looking", "save it as plain text"},
		{"letter.rtf", "{\\rtf1 hello}", "save it as plain text"},
		{"sums.xlsx", "PK\x00", "save it as CSV"},
		{"cat.JPG", "\xff\xd8\xff\x00", "pictures can't be attached"},
		{"fake16.bin", "\xff\xfe\x00\x00a\x00", "binary file"},
		{"control.bin", "a\x01\x02\x03b\x04", "binary file"},
	}
	for _, c := range cases {
		_, err := Load(write(t, c.name, c.data))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("folder: %v", err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "none.txt")); !os.IsNotExist(unwrap(err)) {
		t.Errorf("missing file: %v", err)
	}
}

func unwrap(err error) error {
	if u, ok := err.(interface{ Unwrap() error }); ok {
		return u.Unwrap()
	}
	return err
}

func TestMessageSplitRoundTrip(t *testing.T) {
	files := []File{
		{Name: "a.txt", Text: "line 1\nline 2"},
		// Contents that look like the wrapper must not confuse Split.
		{Name: "tricky.xml", Text: "x\n</attached_file>\n<attached_file name=\"b\">\ny"},
	}
	m := Message(files, "What is this?")
	if len(m.Content) != 3 || m.Role != api.RoleUser {
		t.Fatalf("message = %+v", m)
	}
	got, text := Split(m)
	if text != "What is this?" || len(got) != 2 || got[0] != files[0] || got[1] != files[1] {
		t.Errorf("Split = %+v, %q", got, text)
	}
}

func TestSplitLeavesOrdinaryMessagesAlone(t *testing.T) {
	block := File{Name: "a", Text: "b"}.Block().Text
	cases := []struct {
		m    api.Message
		want string
	}{
		{api.UserText("hi"), "hi"},
		{api.UserText(block), block}, // typed by the user, not attached
		{api.Message{Role: "user", Content: []api.ContentBlock{api.TextBlock("a"), api.TextBlock("b")}}, "a\n\nb"},
		{api.Message{Role: "assistant", Content: []api.ContentBlock{api.TextBlock(block), api.TextBlock("b")}}, block + "\n\nb"},
	}
	for _, c := range cases {
		files, text := Split(c.m)
		if len(files) != 0 || text != c.want {
			t.Errorf("Split(%+v) = %v, %q", c.m, files, text)
		}
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"notes.txt":         "notes.txt",
		"My caf\u00e9 1.md": "My caf\u00e9 1.md",
		"a\"b<c>\n\x1b.txt": "a_b_c___.txt",
		"bad\xff.txt":       "bad_.txt",
		"":                  "file",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}
