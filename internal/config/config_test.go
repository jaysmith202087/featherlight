package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testKey = "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghij0123456789-_WXYZ"

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// newStore returns a Store in a temporary folder with an empty environment
// (plus any extra variables), so the developer's real settings and
// ANTHROPIC_API_KEY never leak into tests.
func newStore(t *testing.T, env map[string]string) *Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fl")
	if env == nil {
		env = map[string]string{}
	}
	env[EnvHome] = dir
	s, err := Open(envMap(env))
	if err != nil {
		t.Fatal(err)
	}
	if s.Dir != dir {
		t.Fatalf("Dir = %q; want %q", s.Dir, dir)
	}
	return s
}

func TestDirFor(t *testing.T) {
	j := filepath.Join
	tests := []struct {
		goos string
		env  map[string]string
		want string
		err  bool
	}{
		{"windows", map[string]string{"AppData": `C:\Users\amy\AppData\Roaming`}, j(`C:\Users\amy\AppData\Roaming`, "featherlight"), false},
		{"windows", map[string]string{"APPDATA": `C:\Users\bo\AppData\Roaming`}, j(`C:\Users\bo\AppData\Roaming`, "featherlight"), false},
		{"windows", map[string]string{}, "", true},
		{"darwin", map[string]string{"HOME": "/Users/amy"}, "/Users/amy/Library/Application Support/featherlight", false},
		{"darwin", map[string]string{}, "", true},
		{"linux", map[string]string{"HOME": "/home/amy"}, "/home/amy/.config/featherlight", false},
		{"linux", map[string]string{"HOME": "/home/amy", "XDG_CONFIG_HOME": "/cfg"}, "/cfg/featherlight", false},
		{"linux", map[string]string{"HOME": "/home/amy", "XDG_CONFIG_HOME": "relative"}, "/home/amy/.config/featherlight", false},
		{"freebsd", map[string]string{"HOME": "/home/amy"}, "/home/amy/.config/featherlight", false},
		{"linux", map[string]string{}, "", true},
		{"plan9", map[string]string{"home": "/usr/amy"}, "/usr/amy/lib/featherlight", false},
	}
	for _, tt := range tests {
		got, err := dirFor(tt.goos, envMap(tt.env))
		if tt.err {
			if err == nil || !strings.Contains(err.Error(), EnvHome) {
				t.Errorf("%s %v: err = %v; want one that mentions %s", tt.goos, tt.env, err, EnvHome)
			}
			continue
		}
		if err != nil || got != filepath.FromSlash(tt.want) && got != tt.want {
			t.Errorf("%s %v: got %q, %v; want %q", tt.goos, tt.env, got, err, tt.want)
		}
	}
}

func TestDirForHomeOverride(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "portable")
	for _, goos := range []string{"windows", "darwin", "linux"} {
		got, err := dirFor(goos, envMap(map[string]string{EnvHome: abs, "HOME": "/ignored", "AppData": "/ignored"}))
		if err != nil || got != abs {
			t.Errorf("%s: got %q, %v; want %q", goos, got, err, abs)
		}
	}
	// A relative FEATHERLIGHT_HOME is made absolute.
	got, err := dirFor("linux", envMap(map[string]string{EnvHome: "rel"}))
	if err != nil || !filepath.IsAbs(got) || filepath.Base(got) != "rel" {
		t.Errorf("relative: got %q, %v", got, err)
	}
}

func TestLoadMissingGivesDefaults(t *testing.T) {
	s := newStore(t, nil)
	c, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c != Default() {
		t.Errorf("got %+v; want %+v", c, Default())
	}
	if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("Load created the settings folder; it should only read")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s := newStore(t, nil)
	want := Config{Version: CurrentVersion, Model: "claude-haiku-4-5", MaxTokens: 2048}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
	b, _ := os.ReadFile(s.ConfigPath())
	if !strings.HasSuffix(string(b), "\n") || !strings.Contains(string(b), `"model": "claude-haiku-4-5"`) {
		t.Errorf("config.json not readable by people:\n%s", b)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(s.Dir)
		if fi.Mode().Perm() != 0o700 {
			t.Errorf("folder mode = %v; want 0700", fi.Mode().Perm())
		}
	}
	// No temporary files left behind.
	entries, _ := os.ReadDir(s.Dir)
	if len(entries) != 1 {
		t.Errorf("folder has %d entries; want only config.json", len(entries))
	}
}

func TestSaveFillsVersion(t *testing.T) {
	s := newStore(t, nil)
	if err := s.Save(Config{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(s.ConfigPath())
	var raw map[string]interface{}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["version"] != float64(CurrentVersion) {
		t.Errorf("version = %v", raw["version"])
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadVariants(t *testing.T) {
	tests := []struct {
		name, body string
		want       Config
		errHas     string
	}{
		{"partial", `{"model":"x"}`, Config{Version: 1, Model: "x", MaxTokens: DefaultMaxTokens}, ""},
		{"bom from Notepad", "\uFEFF" + `{"version":1,"max_tokens":300}`, Config{Version: 1, MaxTokens: 300}, ""},
		{"empty", "  \n", Default(), ""},
		{"unknown fields kept quiet", `{"version":1,"future":true}`, Default(), ""},
		{"negative tokens", `{"version":1,"max_tokens":-5}`, Default(), ""},
		{"damaged", `{"model":`, Default(), "damaged"},
		{"newer format", `{"version":99}`, Config{Version: 99, MaxTokens: DefaultMaxTokens}, "newer Featherlight"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore(t, nil)
			writeFile(t, s.ConfigPath(), tt.body)
			got, err := s.Load()
			if tt.errHas == "" && err != nil {
				t.Fatalf("err = %v", err)
			}
			if tt.errHas != "" {
				var fe *FileError
				if !errors.As(err, &fe) || !strings.Contains(err.Error(), tt.errHas) || !strings.Contains(err.Error(), s.ConfigPath()) {
					t.Fatalf("err = %v; want FileError naming the file and %q", err, tt.errHas)
				}
			}
			if got != tt.want {
				t.Errorf("got %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestLoadTooLarge(t *testing.T) {
	s := newStore(t, nil)
	writeFile(t, s.ConfigPath(), `{"model":"`+strings.Repeat("a", maxFileSize)+`"}`)
	if _, err := s.Load(); err == nil {
		t.Fatal("huge config.json loaded")
	}
}

func TestLoadUnreadable(t *testing.T) {
	s := newStore(t, nil)
	// A folder where the file should be can't be read on any OS.
	if err := os.MkdirAll(s.ConfigPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := s.Load()
	var fe *FileError
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v; want *FileError", err)
	}
}

func TestSaveIntoBlockedFolder(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "file")
	writeFile(t, blocker, "x")
	s, _ := Open(envMap(map[string]string{EnvHome: filepath.Join(blocker, "sub")}))
	err := s.Save(Default())
	var fe *FileError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), "settings folder") {
		t.Fatalf("err = %v; want FileError about the folder", err)
	}
}

func TestPlainOSError(t *testing.T) {
	if got := plainOSError(fmt.Errorf("wrap: %w", os.ErrPermission)); got != "permission denied" {
		t.Errorf("got %q", got)
	}
	if got := plainOSError(&os.PathError{Op: "open", Path: "/x", Err: errors.New("disk on fire")}); got != "disk on fire" {
		t.Errorf("got %q", got)
	}
}

func TestStoreReadWriteFile(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "fl")}
	if _, err := s.ReadFile("models.json"); !os.IsNotExist(err) {
		t.Fatalf("missing file: err = %v", err)
	}
	if err := s.WriteFile("models.json", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	b, err := s.ReadFile("models.json")
	if err != nil || string(b) != `{"a":1}` {
		t.Fatalf("read %q, %v", b, err)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(s.Dir, "models.json"))
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v", fi.Mode().Perm())
		}
	}
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, KeyFileName} {
		if err := s.WriteFile(bad, nil); err == nil {
			t.Errorf("WriteFile(%q) should fail", bad)
		}
		if _, err := s.ReadFile(bad); err == nil {
			t.Errorf("ReadFile(%q) should fail", bad)
		}
	}
	if err := s.WriteFile("big", make([]byte, maxFileSize+1)); err == nil {
		t.Error("oversized write should fail")
	}
}

func TestContextBudget(t *testing.T) {
	cases := map[int]int{0: DefaultContextBudget, -1: 0, -50: 0, 5000: 5000}
	for set, want := range cases {
		if got := (Config{ContextBudget: set}).Budget(); got != want {
			t.Errorf("Budget() with %d = %d, want %d", set, got, want)
		}
	}
}
