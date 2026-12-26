// Package config finds Featherlight's settings folder and reads and writes
// the settings file and the API key file in it.
//
// The folder is per user and per OS:
//
//	Windows  %AppData%\featherlight
//	macOS    ~/Library/Application Support/featherlight
//	Linux    $XDG_CONFIG_HOME/featherlight, or ~/.config/featherlight
//
// FEATHERLIGHT_HOME overrides it (for example to run from a USB stick).
//
// The API key lives in its own file, "api-key", never in config.json, so the
// settings can be shared or pasted into a bug report safely. On Linux and
// macOS the key file is readable only by its owner (mode 0600) inside a
// folder only the owner can open (0700). On Windows, %AppData% is already
// private to the user account. The environment variable ANTHROPIC_API_KEY,
// when set, is used instead of the saved key.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Environment variables Featherlight reads.
const (
	EnvAPIKey = "ANTHROPIC_API_KEY"
	EnvHome   = "FEATHERLIGHT_HOME"
)

// File names inside the settings folder.
const (
	DirName        = "featherlight"
	ConfigFileName = "config.json"
	KeyFileName    = "api-key"
)

// CurrentVersion is the config.json format version this build writes.
const CurrentVersion = 1

// DefaultMaxTokens is the longest reply asked for unless the user changes it.
// Short enough to keep costs and waiting time low on slow connections.
const DefaultMaxTokens = 1024

// maxFileSize caps how much of config.json or api-key is read, so a wrong or
// damaged file can't use up memory on a small machine.
const maxFileSize = 64 << 10

// Config is the contents of config.json.
type Config struct {
	// Version is the file format version.
	Version int `json:"version"`
	// Model is the model ID to use. Empty means Featherlight's default.
	Model string `json:"model,omitempty"`
	// MaxTokens is the longest reply to ask for.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Color is "auto" (colors where the terminal supports them; also when
	// empty), "always" or "never". The FEATHERLIGHT_COLOR and NO_COLOR
	// environment variables take precedence.
	Color string `json:"color,omitempty"`
	// Autosave, when true, saves every chat to the chats folder after each
	// reply, so nothing is lost if the laptop's battery dies. Off unless
	// the user turns it on: by default nothing is kept on disk unless they
	// type /save.
	Autosave bool `json:"autosave,omitempty"`
	// SpendingCap is a monthly budget in US dollars for Featherlight's own
	// cost estimates (0: none). Featherlight warns when this month's
	// estimated spending reaches 80% of it and again when it is reached.
	// It is a warning, not a hard limit: the Anthropic Console's spend
	// limit is the real one.
	SpendingCap float64 `json:"spending_cap_usd,omitempty"`
	// HideCost turns off the short tokens-and-cost line shown after each
	// reply in an interactive chat. /cost still works.
	HideCost bool `json:"hide_cost,omitempty"`
	// ContextBudget is the most tokens of conversation a chat sends with
	// each message: past it, the oldest messages stop being sent (they are
	// kept on screen and in saved chats). 0 means DefaultContextBudget;
	// a negative number turns trimming off (the whole conversation is
	// always sent, until the model's limit).
	ContextBudget int `json:"context_budget,omitempty"`
	// NoPromptCache turns off prompt caching in chats. Caching is on
	// unless this is set: with it, the part of the conversation Claude has
	// already seen costs about a tenth of the usual price on the next
	// message (if it comes within 5 minutes).
	NoPromptCache bool `json:"prompt_cache_off,omitempty"`
}

// DefaultContextBudget is the chat token budget unless the user changes it:
// roughly 25 pages of text, enough for long chats while keeping the cost of
// each message bounded.
const DefaultContextBudget = 32000

// Budget returns the context budget to use: the setting, the default, or 0
// when trimming is off.
func (c Config) Budget() int {
	switch {
	case c.ContextBudget < 0:
		return 0
	case c.ContextBudget == 0:
		return DefaultContextBudget
	}
	return c.ContextBudget
}

// Default returns the settings used before anything is saved.
func Default() Config {
	return Config{Version: CurrentVersion, MaxTokens: DefaultMaxTokens}
}

// Store is the settings folder for one user.
type Store struct {
	// Dir is the settings folder.
	Dir string
	// Getenv reads environment variables; os.Getenv if nil.
	Getenv func(string) string
	// goos is runtime.GOOS unless a test changes it.
	goos string
}

// Open returns the Store for the current user. getenv is usually os.Getenv;
// nil means os.Getenv. It does not create the folder.
func Open(getenv func(string) string) (*Store, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	dir, err := dirFor(runtime.GOOS, getenv)
	if err != nil {
		return nil, err
	}
	return &Store{Dir: dir, Getenv: getenv, goos: runtime.GOOS}, nil
}

// dirFor returns the settings folder for an OS, using getenv for the
// environment. It is a separate function so every OS can be tested on one.
func dirFor(goos string, getenv func(string) string) (string, error) {
	if h := strings.TrimSpace(getenv(EnvHome)); h != "" {
		abs, err := filepath.Abs(h)
		if err != nil {
			return "", fmt.Errorf("%s=%q is not a usable folder: %v", EnvHome, h, err)
		}
		return abs, nil
	}
	switch goos {
	case "windows":
		d := getenv("AppData")
		if d == "" {
			d = getenv("APPDATA")
		}
		if d == "" {
			return "", fmt.Errorf("can't find your settings folder: %%AppData%% is not set (set %s to choose a folder)", EnvHome)
		}
		return filepath.Join(d, DirName), nil
	case "darwin", "ios":
		h := getenv("HOME")
		if h == "" {
			return "", fmt.Errorf("can't find your settings folder: $HOME is not set (set %s to choose a folder)", EnvHome)
		}
		return filepath.Join(h, "Library", "Application Support", DirName), nil
	case "plan9":
		h := getenv("home")
		if h == "" {
			return "", fmt.Errorf("can't find your settings folder: $home is not set (set %s to choose a folder)", EnvHome)
		}
		return filepath.Join(h, "lib", DirName), nil
	default:
		// The XDG spec says to ignore a relative XDG_CONFIG_HOME.
		if x := getenv("XDG_CONFIG_HOME"); x != "" && filepath.IsAbs(x) {
			return filepath.Join(x, DirName), nil
		}
		h := getenv("HOME")
		if h == "" {
			return "", fmt.Errorf("can't find your settings folder: $HOME is not set (set %s to choose a folder)", EnvHome)
		}
		return filepath.Join(h, ".config", DirName), nil
	}
}

func (s *Store) getenv(k string) string {
	if s.Getenv == nil {
		return os.Getenv(k)
	}
	return s.Getenv(k)
}

func (s *Store) os() string {
	if s.goos == "" {
		return runtime.GOOS
	}
	return s.goos
}

// ConfigPath is the full path of config.json.
func (s *Store) ConfigPath() string { return filepath.Join(s.Dir, ConfigFileName) }

// KeyPath is the full path of the API key file.
func (s *Store) KeyPath() string { return filepath.Join(s.Dir, KeyFileName) }

// ChatsDirName is the folder, inside the settings folder, where saved
// conversations are kept.
const ChatsDirName = "chats"

// ChatsDir is the full path of the saved-conversations folder. It may not
// exist yet.
func (s *Store) ChatsDir() string { return filepath.Join(s.Dir, ChatsDirName) }

// FileError is a problem reading or writing one of Featherlight's files,
// worded for people.
type FileError struct {
	Path    string
	Problem string
	Err     error
}

func (e *FileError) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Problem)
}

func (e *FileError) Unwrap() error { return e.Err }

// Load reads config.json. A missing file gives Default() and no error. Fields
// left out of the file keep their default values.
func (s *Store) Load() (Config, error) {
	c := Default()
	b, err := readSmall(s.ConfigPath())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, &FileError{Path: s.ConfigPath(), Problem: "can't read the settings file: " + plainOSError(err), Err: err}
	}
	b = bytes.TrimPrefix(b, utf8BOM)
	if len(bytes.TrimSpace(b)) == 0 {
		return c, nil
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), &FileError{Path: s.ConfigPath(),
			Problem: "the settings file is damaged (" + err.Error() + "). Fix it, delete it, or run 'featherlight setup' to write a new one",
			Err:     err}
	}
	if c.Version > CurrentVersion {
		return c, &FileError{Path: s.ConfigPath(),
			Problem: fmt.Sprintf("the settings file was written by a newer Featherlight (format %d; this one knows %d). Update Featherlight", c.Version, CurrentVersion)}
	}
	if c.MaxTokens <= 0 {
		c.MaxTokens = DefaultMaxTokens
	}
	if c.SpendingCap < 0 || c.SpendingCap != c.SpendingCap {
		c.SpendingCap = 0 // a negative or NaN cap means none
	}
	c.Version = CurrentVersion
	return c, nil
}

// Save writes config.json, creating the settings folder if needed.
func (s *Store) Save(c Config) error {
	if c.Version == 0 {
		c.Version = CurrentVersion
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := s.ensureDir(); err != nil {
		return err
	}
	if err := writeAtomic(s.ConfigPath(), b, 0o600); err != nil {
		return &FileError{Path: s.ConfigPath(), Problem: "can't save settings: " + plainOSError(err), Err: err}
	}
	return nil
}

// ensureDir creates the settings folder, private to the user.
func (s *Store) ensureDir() error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return &FileError{Path: s.Dir, Problem: "can't create the settings folder: " + plainOSError(err), Err: err}
	}
	return nil
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// readSmall reads a file of at most maxFileSize bytes.
func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxFileSize {
		return nil, fmt.Errorf("file is larger than %d KB", maxFileSize>>10)
	}
	return b, nil
}

// writeAtomic writes data to a temporary file next to path with the given
// permissions and renames it over path, so a crash or power cut (common on
// laptops with tired batteries) never leaves a half-written file.
func writeAtomic(path string, data []byte, perm os.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	// Set permissions before any secret is written.
	if err = f.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// WriteFileAtomic writes data to path through a temporary file in the same
// folder, so a crash or power cut never leaves a half-written file. perm is
// set before anything is written (Windows ignores it). Errors are worded for
// people (*FileError).
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := writeAtomic(path, data, perm); err != nil {
		return &FileError{Path: path, Problem: "can't save: " + plainOSError(err), Err: err}
	}
	return nil
}

// PlainOSError words common file-system errors for people.
func PlainOSError(err error) string { return plainOSError(err) }

// plainOSError words common file-system errors for people.
func plainOSError(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "permission denied"
	case errors.Is(err, os.ErrNotExist):
		return "not found"
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// ReadFile reads a small data file (such as the model cache) from the
// settings folder. name must be a plain file name.
func (s *Store) ReadFile(name string) ([]byte, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	return readSmall(filepath.Join(s.Dir, name))
}

// WriteFile saves a small data file in the settings folder, creating the
// folder if needed. The file is written atomically and readable only by the
// user.
func (s *Store) WriteFile(name string, data []byte) error {
	if err := checkName(name); err != nil {
		return err
	}
	if len(data) > maxFileSize {
		return fmt.Errorf("%s: too large to save (%d KB limit)", name, maxFileSize>>10)
	}
	if err := s.ensureDir(); err != nil {
		return err
	}
	p := filepath.Join(s.Dir, name)
	if err := writeAtomic(p, data, 0o600); err != nil {
		return &FileError{Path: p, Problem: "can't save: " + plainOSError(err), Err: err}
	}
	return nil
}

// checkName refuses names that would reach outside the settings folder or
// overwrite the key file.
func checkName(name string) error {
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid settings file name %q", name)
	}
	if name == KeyFileName {
		return fmt.Errorf("use SaveKey/StoredKey for the API key file")
	}
	return nil
}
