// Package attach reads text files so they can be sent to Claude along with a
// message, and recognises them again in saved conversations.
//
// An attached file travels as an ordinary text block placed before the
// user's words, wrapped so Claude can tell where it starts and ends:
//
//	<attached_file name="error.log">
//	...the text...
//	</attached_file>
//
// Using plain text blocks keeps saved chats in the same format (older
// Featherlight versions can open them) and works with every model. Only the
// file's name is sent, never the folder it is in.
package attach

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/textin"
)

// Limits. They keep a wrong file from filling a small laptop's memory or
// running up a surprising bill: 256 KB is roughly 70,000 tokens of English,
// about a 150-page book.
const (
	// MaxFile is the largest file accepted, in bytes.
	MaxFile = 256 * 1000
	// MaxTotal is the most text attached to one message, in bytes.
	MaxTotal = 512 * 1000
	// MaxFiles is the most files attached to one message.
	MaxFiles = 10
)

// File is one attached text file.
type File struct {
	Name string // file name without its folder, safe to print and send
	Path string // where it was read from; empty for files in saved chats
	Text string // contents as UTF-8 with "\n" line ends
	// Encoding is what the file was read as (see textin.Decode).
	Encoding textin.Encoding
}

// Lines is the number of lines of text in f.
func (f File) Lines() int {
	if f.Text == "" {
		return 0
	}
	n := strings.Count(f.Text, "\n")
	if !strings.HasSuffix(f.Text, "\n") {
		n++
	}
	return n
}

// Load reads the text file at path. Folders, devices, empty files, files
// over MaxFile and files that aren't text are refused with an error written
// for people.
func Load(path string) (File, error) {
	// Look before opening: opening a named pipe would wait forever.
	fi, err := os.Stat(path)
	if err != nil {
		return File{}, fileError(path, "can't open", err)
	}
	if fi.IsDir() {
		return File{}, fmt.Errorf("%s is a folder; attach the files in it one at a time", path)
	}
	if !fi.Mode().IsRegular() {
		return File{}, fmt.Errorf("%s isn't an ordinary file", path)
	}
	if fi.Size() > MaxFile {
		return File{}, tooLarge(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return File{}, fileError(path, "can't open", err)
	}
	defer f.Close()
	// The size above can be wrong (a growing log, files in /proc), so the
	// limit is enforced again while reading.
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return File{}, fileError(path, "can't read", err)
	}
	if len(b) > MaxFile {
		return File{}, tooLarge(path)
	}
	text, enc, err := decode(b)
	if err != nil {
		return File{}, fmt.Errorf("%s can't be attached: %w", path, explainBinary(path, err))
	}
	if strings.TrimSpace(text) == "" {
		return File{}, fmt.Errorf("%s is empty", path)
	}
	return File{Name: safeName(filepath.Base(path)), Path: path, Text: text, Encoding: enc}, nil
}

func fileError(path, problem string, err error) error {
	return &config.FileError{Path: path, Problem: problem + ": " + config.PlainOSError(err), Err: err}
}

func tooLarge(path string) error {
	return fmt.Errorf("%s is too large to attach (the limit is %d KB); copy the part that matters into a smaller file", path, MaxFile/1000)
}

// decode returns b as UTF-8 text with "\n" line ends, or textin.ErrBinary.
func decode(b []byte) (string, textin.Encoding, error) {
	if bytes.HasPrefix(b, []byte("%PDF-")) || bytes.HasPrefix(b, []byte("{\\rtf")) {
		return "", "", textin.ErrBinary
	}
	text, enc, err := textin.Decode(b)
	if err != nil {
		return "", "", err
	}
	control := 0
	for _, r := range text {
		if r == 0 {
			return "", "", textin.ErrBinary // "UTF-16" that wasn't
		}
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' && r != '\f' && r != 0x1b {
			control++
		}
	}
	// A stray control character or two is fine (logs have them), but text
	// that is full of them is really a binary file without NUL bytes.
	if control*20 > utf8.RuneCountInString(text) {
		return "", "", textin.ErrBinary
	}
	return normalizeNewlines(text), enc, nil
}

func normalizeNewlines(s string) string {
	if strings.IndexByte(s, '\r') < 0 {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// explainBinary adds what to do about common kinds of file that aren't
// plain text.
func explainBinary(path string, err error) error {
	if !errors.Is(err, textin.ErrBinary) {
		return err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf", ".doc", ".docx", ".odt", ".rtf", ".pages":
		return errors.New("only plain text files work; open it in its program, save it as plain text (.txt) and attach that")
	case ".xls", ".xlsx", ".ods", ".numbers":
		return errors.New("only plain text files work; open it in its program, save it as CSV and attach that")
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".heic":
		return errors.New("pictures can't be attached in the terminal chat, only text files")
	}
	return err
}

// safeName makes a file name safe to put in the wrapper and to print:
// control characters, quotes and angle brackets become "_".
func safeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || strings.ContainsRune(`"<>`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	if name == "" {
		return "file"
	}
	return name
}

const (
	openTag  = `<attached_file name="`
	closeTag = "\n</attached_file>"
)

// Block returns the text block that carries f in a message.
func (f File) Block() api.ContentBlock {
	return api.TextBlock(openTag + f.Name + "\">\n" + strings.TrimSuffix(f.Text, "\n") + closeTag)
}

// Message returns a user message with files attached to text: the files
// first and the user's words last, which is the order Claude handles best.
func Message(files []File, text string) api.Message {
	m := api.Message{Role: api.RoleUser}
	for _, f := range files {
		m.Content = append(m.Content, f.Block())
	}
	m.Content = append(m.Content, api.TextBlock(text))
	return m
}

// Split separates a message into its attached files and the words the user
// typed. The last block is always the user's own words, even if they look
// like an attached file.
func Split(m api.Message) (files []File, text string) {
	blocks := m.Content
	for m.Role == api.RoleUser && len(blocks) > 1 {
		f, ok := parse(blocks[0].Text)
		if !ok {
			break
		}
		files = append(files, f)
		blocks = blocks[1:]
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return files, strings.Join(parts, "\n\n")
}

func parse(s string) (File, bool) {
	if !strings.HasPrefix(s, openTag) || !strings.HasSuffix(s, closeTag) {
		return File{}, false
	}
	s = s[len(openTag) : len(s)-len(closeTag)]
	i := strings.Index(s, "\">\n")
	if i < 0 || strings.ContainsAny(s[:i], "\n\"") {
		return File{}, false
	}
	return File{Name: safeName(s[:i]), Text: s[i+3:]}, true
}
