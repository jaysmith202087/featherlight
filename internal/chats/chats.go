// Package chats saves conversations to files and reads them back.
//
// A saved chat is one small JSON file (see docs/CHATS.md for the format),
// kept by default in the "chats" folder inside Featherlight's settings
// folder. JSON keeps chats easy to back up, read, edit and move to another
// machine; there is no database.
package chats

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// Format names the file format in every saved chat, so other files that
// happen to be JSON are recognised and refused.
const Format = "featherlight-chat"

// Version is the newest format version this build reads and the one it
// writes. Files from a newer Featherlight are refused with a clear message
// rather than half-read.
const Version = 1

// Ext is the file extension of saved chats.
const Ext = ".json"

// MaxFileSize caps the size of a chat file. A long text conversation is a few
// hundred kilobytes, and each message can carry up to half a megabyte of
// attached files; the cap stops a wrong file (a video renamed .json) from
// filling the memory of a 1 GB laptop.
const MaxFileSize = 32 << 20

// maxNameRunes caps the length of a chat's file name (without extension),
// well inside the 255-character limit of every file system and the 260
// character path limit of old Windows.
const maxNameRunes = 60

// Chat is one saved conversation.
type Chat struct {
	Format  string    `json:"format"`
	Version int       `json:"version"`
	Title   string    `json:"title,omitempty"`
	Model   string    `json:"model,omitempty"`
	System  string    `json:"system,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Messages alternate user and assistant turns, starting with the user
	// and ending with Claude; each holds text blocks only.
	Messages []api.Message `json:"messages"`
}

// Encode returns c as indented JSON, ready to save. It fills in Format and
// Version and checks the messages.
func Encode(c *Chat) ([]byte, error) {
	cc := *c
	cc.Format, cc.Version = Format, Version
	if cc.Messages == nil {
		cc.Messages = []api.Message{}
	}
	if err := checkMessages(cc.Messages); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep "<", ">" and "&" readable in the file
	enc.SetIndent("", "  ")
	if err := enc.Encode(&cc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode reads a chat from JSON and checks it. A UTF-8 byte-order mark (left
// by Notepad on Windows) is allowed.
func Decode(b []byte) (*Chat, error) {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var c Chat
	if err := json.Unmarshal(b, &c); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("not a Featherlight chat file (it isn't valid JSON near byte %d)", se.Offset)
		}
		return nil, errors.New("not a Featherlight chat file (" + err.Error() + ")")
	}
	if c.Format != Format {
		return nil, errors.New("not a Featherlight chat file")
	}
	if c.Version < 1 {
		return nil, fmt.Errorf("unknown chat file version %d", c.Version)
	}
	if c.Version > Version {
		return nil, fmt.Errorf("this chat was saved by a newer Featherlight (file version %d); update Featherlight to open it", c.Version)
	}
	if err := checkMessages(c.Messages); err != nil {
		return nil, err
	}
	return &c, nil
}

// checkMessages makes sure msgs is a conversation the API will accept when
// the next message is added: user and assistant turns alternating, user
// first and Claude last, each with non-empty text and nothing else.
func checkMessages(msgs []api.Message) error {
	for i, m := range msgs {
		want := api.RoleUser
		if i%2 == 1 {
			want = api.RoleAssistant
		}
		if m.Role != want {
			return fmt.Errorf("message %d should be from %s, not %q (turns must alternate, starting with you)", i+1, who(want), m.Role)
		}
		if len(m.Content) == 0 {
			return fmt.Errorf("message %d is empty", i+1)
		}
		for _, b := range m.Content {
			if b.Type != "text" {
				return fmt.Errorf("message %d holds %q content, which this version can't open", i+1, b.Type)
			}
			if strings.TrimSpace(b.Text) == "" {
				return fmt.Errorf("message %d is empty", i+1)
			}
			if !utf8.ValidString(b.Text) {
				return fmt.Errorf("message %d isn't valid text", i+1)
			}
		}
	}
	if len(msgs)%2 == 1 {
		return fmt.Errorf("the last message (%d) has no reply from Claude", len(msgs))
	}
	return nil
}

func who(role string) string {
	if role == api.RoleUser {
		return "you"
	}
	return "Claude"
}

// Save writes c to path atomically, readable only by the user, creating the
// folder (also private) if needed.
func Save(path string, c *Chat) error {
	data, err := Encode(c)
	if err != nil {
		return err
	}
	if len(data) > MaxFileSize {
		// It couldn't be opened again.
		return fmt.Errorf("the conversation is too large to save (limit %d MB); use /export for a copy to read, and /new to start afresh", MaxFileSize>>20)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return &config.FileError{Path: filepath.Dir(path), Problem: "can't create the folder: " + config.PlainOSError(err), Err: err}
	}
	return config.WriteFileAtomic(path, data, 0o600)
}

// Load reads and checks the chat saved at path.
func Load(path string) (*Chat, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, &config.FileError{Path: path, Problem: "can't open: " + config.PlainOSError(err), Err: err}
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.IsDir() {
		return nil, &config.FileError{Path: path, Problem: "is a folder, not a chat file", Err: errors.New("is a directory")}
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, &config.FileError{Path: path, Problem: "can't read: " + config.PlainOSError(err), Err: err}
	}
	if len(b) > MaxFileSize {
		return nil, fmt.Errorf("%s: too large for a chat file (limit %d MB)", path, MaxFileSize>>20)
	}
	c, err := Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Entry is one saved chat in a folder listing.
type Entry struct {
	Name    string // file name without the extension
	Path    string
	Updated time.Time // file modification time
	Size    int64
}

// List returns the saved chats in dir, most recently changed first. A
// folder that doesn't exist yet holds no chats. Files that start with "."
// (temporary files) are skipped; other files are listed without being
// opened, so listing stays quick on a slow disk.
func List(dir string) ([]Entry, error) {
	des, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &config.FileError{Path: dir, Problem: "can't list: " + config.PlainOSError(err), Err: err}
	}
	var out []Entry
	for _, de := range des {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), Ext) {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue // removed while listing
		}
		out = append(out, Entry{
			Name:    name[:len(name)-len(Ext)],
			Path:    filepath.Join(dir, name),
			Updated: fi.ModTime(),
			Size:    fi.Size(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Updated.Equal(out[j].Updated) {
			return out[i].Updated.After(out[j].Updated)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Find looks in dir for the chat file name, ignoring case ("trip" finds
// "Trip.json" on Linux too, as it would on Windows and macOS). It returns
// the path and whether a file was found.
func Find(dir, name string) (string, bool) {
	p := filepath.Join(dir, name)
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p, true
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return p, false
	}
	for _, de := range des {
		if !de.IsDir() && strings.EqualFold(de.Name(), name) {
			return filepath.Join(dir, de.Name()), true
		}
	}
	return p, false
}

// FileName turns a name the user typed ("Trip plans") into a file name for
// the chats folder ("Trip plans.json"). Case and spaces are kept so the file
// is easy to find; quotes around the name are dropped, and characters that Windows, macOS or Linux refuse in file
// names become "-". A trailing ".json" is accepted. It fails when nothing
// usable is left.
func FileName(name string) (string, error) {
	n := Unquote(name)
	if strings.EqualFold(filepath.Ext(n), Ext) {
		n = n[:len(n)-len(Ext)]
	}
	var b strings.Builder
	for _, r := range n {
		switch {
		case r < 0x20 || r == 0x7f || unicode.Is(unicode.Cc, r):
			b.WriteRune('-')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('-')
		case r == utf8.RuneError:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	// Windows drops trailing dots and spaces; leading dots hide the file
	// on macOS and Linux (and Featherlight skips such files).
	n = strings.Trim(b.String(), ". ")
	n = truncateRunes(n, maxNameRunes)
	n = strings.TrimRight(n, ". ")
	if strings.Trim(n, "-") == "" {
		return "", fmt.Errorf("%q can't be used as a chat name; use letters or numbers", strings.TrimSpace(name))
	}
	if reservedOnWindows(n) {
		n += "-chat"
	}
	return n + Ext, nil
}

// reservedOnWindows reports whether name is a device name that Windows
// refuses as a file name (with any extension): CON, PRN, AUX, NUL, COM1-9,
// LPT1-9.
func reservedOnWindows(name string) bool {
	base := strings.ToUpper(name)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '1' && base[3] <= '9'
	}
	return false
}

// AutoName makes a file name for a chat saved without a name: the date and
// time, then the first few words of the first message, for example
// "2026-12-23 1641 how do I fix my wifi.json".
func AutoName(t time.Time, firstMessage string) string {
	stamp := t.Format("2006-01-02 1504")
	words := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || unicode.Is(unicode.Cc, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, Title(firstMessage, 30))
	words = strings.TrimRightFunc(words, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	words = strings.Join(strings.Fields(words), " ")
	if words != "" {
		if n, err := FileName(stamp + " " + words); err == nil {
			return n
		}
	}
	return stamp + Ext
}

// Title makes a short one-line title from text: its first non-empty line,
// cut at a word boundary to at most max characters.
func Title(text string, max int) string {
	line := ""
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			line = l
			break
		}
	}
	line = strings.Join(strings.Fields(line), " ")
	if utf8.RuneCountInString(line) <= max {
		return line
	}
	cut := truncateRunes(line, max)
	if i := strings.LastIndexByte(cut, ' '); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-") + "..."
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// Unquote trims spaces and one pair of quotes around a name or path: people
// type them out of habit, and terminals add them to a dragged file's path.
func Unquote(s string) string {
	s = strings.TrimSpace(s)
	if n := len(s); n >= 2 && (s[0] == '"' || s[0] == '\'') && s[n-1] == s[0] {
		s = strings.TrimSpace(s[1 : n-1])
	}
	return s
}

// IsPath reports whether what the user typed after /save or /load is a path
// to a file (it has a folder separator or starts with "~") rather than a
// name in the chats folder.
func IsPath(s string) bool {
	return strings.ContainsAny(s, `/\`) || strings.HasPrefix(s, "~") ||
		(len(s) >= 2 && s[1] == ':' && (s[0]|0x20) >= 'a' && (s[0]|0x20) <= 'z')
}

// ExpandPath turns a path the user typed into a full path: "~" at the start
// means the home folder (from home, which may be empty if unknown), and
// ".json" is added when the file name has no extension.
func ExpandPath(p, home string) (string, error) { return ExpandPathExt(p, home, Ext) }

// ExpandPathExt is ExpandPath adding ext (such as ".md") instead of ".json".
func ExpandPathExt(p, home, ext string) (string, error) {
	p = Unquote(p)
	if p == "" || strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`) || p == "~" {
		return "", errors.New("that's a folder; add a file name, for example ~/chats/trip.json")
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home == "" {
			return "", errors.New("can't tell where your home folder is; type the full path")
		}
		p = filepath.Join(home, p[1:])
	}
	if filepath.Ext(p) == "" {
		p += ext
	}
	return filepath.Clean(p), nil
}
