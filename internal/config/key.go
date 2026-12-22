package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
)

// Source says where an API key came from.
type Source int

// Key sources, in the order they are checked.
const (
	SourceNone Source = iota // no key anywhere
	SourceEnv                // the ANTHROPIC_API_KEY environment variable
	SourceFile               // the api-key file in the settings folder
)

func (s Source) String() string {
	switch s {
	case SourceEnv:
		return "the " + EnvAPIKey + " environment variable"
	case SourceFile:
		return "the saved key file"
	}
	return "nowhere"
}

// Key is an API key and where it came from. Printing a Key with fmt (%v, %s,
// %+v, %#v) or encoding it as JSON shows only a masked form, so the key can't
// end up in a log or error message by accident. Use Value to get the key.
type Key struct {
	value  string
	Source Source
	// Path is the key file, when Source is SourceFile.
	Path string
}

// Value returns the API key itself. Pass it only to the API client.
func (k Key) Value() string { return k.value }

// IsSet reports whether there is a key.
func (k Key) IsSet() bool { return k.value != "" }

// Masked returns a form that is safe to show, like "sk-ant-...WXYZ".
func (k Key) Masked() string { return api.MaskKey(k.value) }

// String returns the masked key.
func (k Key) String() string { return k.Masked() }

// GoString returns the masked key, for %#v.
func (k Key) GoString() string {
	return fmt.Sprintf("config.Key{%s from %s}", k.Masked(), k.Source)
}

// MarshalText returns the masked key, so JSON and other encoders never
// write the real one.
func (k Key) MarshalText() ([]byte, error) { return []byte(k.Masked()), nil }

// KeyPrefix is how Anthropic API keys start.
const KeyPrefix = "sk-ant-"

// Key length limits. Real keys are about 108 characters.
const (
	minKeyLen = 20
	maxKeyLen = 512
)

// KeyError explains why a pasted key was not accepted.
type KeyError struct{ Problem string }

func (e *KeyError) Error() string { return e.Problem }

// CleanKey tidies a pasted key and checks that it looks like an API key. It
// removes surrounding spaces, quotes, a byte-order mark and a leading
// "ANTHROPIC_API_KEY=" (people often copy the whole line from a guide).
//
// It returns a *KeyError if the text can't be a key. If the key doesn't start
// with "sk-ant-" it is returned with a warning, since it may be a key for a
// different service.
func CleanKey(raw string) (key, warning string, err error) {
	k := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
	for _, p := range []string{"export ", "set "} {
		if len(k) > len(p) && strings.EqualFold(k[:len(p)], p) {
			k = strings.TrimSpace(k[len(p):])
		}
	}
	if strings.HasPrefix(k, EnvAPIKey+"=") {
		k = strings.TrimSpace(k[len(EnvAPIKey)+1:])
	}
	if len(k) >= 2 && (k[0] == '"' || k[0] == '\'') && k[len(k)-1] == k[0] {
		k = strings.TrimSpace(k[1 : len(k)-1])
	}
	switch {
	case k == "":
		return "", "", &KeyError{"No key was entered."}
	case strings.ContainsAny(k, " \t\r\n"):
		return "", "", &KeyError{"That has spaces or line breaks in the middle, so it isn't a single key. Copy just the key and try again."}
	}
	for _, r := range k {
		if r < 0x21 || r > 0x7e {
			return "", "", &KeyError{"That contains characters an API key never has. Copy the key again from the Anthropic Console."}
		}
	}
	switch {
	case len(k) < minKeyLen:
		return "", "", &KeyError{"That is too short to be an API key. Copy the whole key; it starts with \"sk-ant-\"."}
	case len(k) > maxKeyLen:
		return "", "", &KeyError{"That is too long to be an API key. Copy just the key."}
	}
	if !strings.HasPrefix(k, KeyPrefix) {
		warning = "Anthropic API keys start with \"" + KeyPrefix + "\"; this one doesn't, so it may be a key for a different service."
	}
	return k, warning, nil
}

// ResolveKey finds the API key to use: ANTHROPIC_API_KEY if it is set, else
// the saved key file. warnings lists problems that were fixed or that the
// user should know about (such as a key file others could read). A missing
// key is not an error: the returned Key has Source SourceNone.
func (s *Store) ResolveKey() (k Key, warnings []string, err error) {
	if v := strings.TrimSpace(s.getenv(EnvAPIKey)); v != "" {
		clean, _, cerr := CleanKey(v)
		if cerr != nil {
			return Key{}, nil, fmt.Errorf("%s is set but isn't a usable key: %v", EnvAPIKey, cerr)
		}
		return Key{value: clean, Source: SourceEnv}, nil, nil
	}
	return s.StoredKey()
}

// StoredKey reads the saved key file, ignoring ANTHROPIC_API_KEY. A missing
// file gives a Key with Source SourceNone and no error.
func (s *Store) StoredKey() (k Key, warnings []string, err error) {
	path := s.KeyPath()
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Key{}, nil, nil
	}
	if err != nil {
		return Key{}, nil, &FileError{Path: path, Problem: "can't read the key file: " + plainOSError(err), Err: err}
	}
	if fi.IsDir() {
		return Key{}, nil, &FileError{Path: path, Problem: "is a folder, but should be the key file"}
	}
	if w := s.tightenKeyPerms(path, fi.Mode()); w != "" {
		warnings = append(warnings, w)
	}
	b, err := readSmall(path)
	if err != nil {
		return Key{}, warnings, &FileError{Path: path, Problem: "can't read the key file: " + plainOSError(err), Err: err}
	}
	b = bytes.TrimPrefix(b, utf8BOM)
	// The file holds one line; ignore anything after it (such as a note
	// added by hand in a text editor).
	if i := bytes.IndexAny(b, "\r\n"); i >= 0 {
		rest := bytes.TrimSpace(b[i:])
		b = b[:i]
		if len(rest) > 0 {
			warnings = append(warnings, path+": only the first line is used as the key")
		}
	}
	clean, _, cerr := CleanKey(string(b))
	if cerr != nil {
		return Key{}, warnings, &FileError{Path: path,
			Problem: "the saved key isn't usable (" + cerr.Error() + ") Run 'featherlight setup' to save it again",
			Err:     cerr}
	}
	return Key{value: clean, Source: SourceFile, Path: path}, warnings, nil
}

// tightenKeyPerms makes a key file that others can read private again, the
// way ssh insists on private key files. It returns a warning to show, or "".
func (s *Store) tightenKeyPerms(path string, mode os.FileMode) string {
	if s.os() == "windows" || mode.Perm()&0o077 == 0 {
		return ""
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Sprintf("%s: other users on this computer can read your API key, and it couldn't be fixed (%s). Move the settings folder to a private place", path, plainOSError(err))
	}
	if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o077 != 0 {
		return fmt.Sprintf("%s: this drive can't limit who reads files, so other users of this computer may be able to read your API key", path)
	}
	return fmt.Sprintf("%s: other users on this computer could read your API key; it is now private to you", path)
}

// SaveKey checks key with CleanKey and writes it to the key file, readable
// only by the user. It returns a warning if the drive can't make the file
// private (for example a FAT32 USB stick).
func (s *Store) SaveKey(raw string) (warning string, err error) {
	key, _, err := CleanKey(raw)
	if err != nil {
		return "", err
	}
	if err := s.ensureDir(); err != nil {
		return "", err
	}
	path := s.KeyPath()
	if err := writeAtomic(path, []byte(key+"\n"), 0o600); err != nil {
		return "", &FileError{Path: path, Problem: "can't save the key: " + plainOSError(err), Err: err}
	}
	if s.os() != "windows" {
		if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o077 != 0 {
			return fmt.Sprintf("%s: this drive can't limit who reads files, so other users of this computer may be able to read your API key", path), nil
		}
	}
	return "", nil
}

// DeleteKey removes the saved key file. It reports whether there was one.
func (s *Store) DeleteKey() (bool, error) {
	err := os.Remove(s.KeyPath())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, &FileError{Path: s.KeyPath(), Problem: "can't delete the key file: " + plainOSError(err), Err: err}
	}
	return true, nil
}
