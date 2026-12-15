package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestCleanKey(t *testing.T) {
	tests := []struct {
		name, in, want string
		warn           bool
	}{
		{"plain", testKey, testKey, false},
		{"spaces and newline", "  " + testKey + "\r\n", testKey, false},
		{"BOM", "\uFEFF" + testKey, testKey, false},
		{"double quotes", `"` + testKey + `"`, testKey, false},
		{"single quotes", `'` + testKey + `'`, testKey, false},
		{"env line", EnvAPIKey + "=" + testKey, testKey, false},
		{"export line", "export " + EnvAPIKey + "=\"" + testKey + "\"", testKey, false},
		{"windows set line", "set " + EnvAPIKey + "=" + testKey, testKey, false},
		{"other service", "sk-proj-abcdefghijklmnopqrstuvwxyz", "sk-proj-abcdefghijklmnopqrstuvwxyz", true},
	}
	for _, tt := range tests {
		got, warn, err := CleanKey(tt.in)
		if err != nil || got != tt.want || (warn != "") != tt.warn {
			t.Errorf("%s: got %q, warn %q, err %v", tt.name, got, warn, err)
		}
	}
}

func TestCleanKeyRejects(t *testing.T) {
	tests := map[string]string{
		"empty":       "   ",
		"quotes only": `""`,
		"inner space": "sk-ant-api03 ABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"two lines":   testKey + "\n" + testKey,
		"tab":         "sk-ant-api03\tABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"non-ascii":   "sk-ant-api03-ÄBCDEFGHIJKLMNOPQRSTUVWXYZ",
		"control":     "sk-ant-api03-\x00BCDEFGHIJKLMNOPQRSTUVWXYZ",
		"short":       "sk-ant-abc",
		"long":        "sk-ant-" + strings.Repeat("a", 600),
	}
	for name, in := range tests {
		_, _, err := CleanKey(in)
		var ke *KeyError
		if !errors.As(err, &ke) {
			t.Errorf("%s: err = %v; want *KeyError", name, err)
			continue
		}
		// The rejection message must never repeat the key.
		if len(in) > 12 && strings.Contains(err.Error(), strings.TrimSpace(in)) {
			t.Errorf("%s: error repeats the input: %v", name, err)
		}
	}
}

func TestKeyNeverPrints(t *testing.T) {
	k := Key{value: testKey, Source: SourceFile, Path: "/x/api-key"}
	outs := []string{
		fmt.Sprint(k), fmt.Sprintf("%v", k), fmt.Sprintf("%+v", k), fmt.Sprintf("%#v", k),
		fmt.Sprintf("%s", k), fmt.Sprint(&k), fmt.Sprintf("%v", []Key{k}),
		fmt.Sprintf("%v", struct{ K Key }{k}),
	}
	b, err := json.Marshal(struct{ K Key }{k})
	if err != nil {
		t.Fatal(err)
	}
	outs = append(outs, string(b))
	for _, o := range outs {
		if strings.Contains(o, testKey) || strings.Contains(o, "ABCDEFGHIJ") {
			t.Errorf("key leaked: %s", o)
		}
		if !strings.Contains(o, "WXYZ") {
			t.Errorf("masked key missing from %q", o)
		}
	}
	if k.Value() != testKey || !k.IsSet() {
		t.Error("Value lost the key")
	}
}

func TestSourceString(t *testing.T) {
	for s, want := range map[Source]string{SourceNone: "nowhere", SourceEnv: EnvAPIKey, SourceFile: "key file"} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("%d: %q", s, s.String())
		}
	}
}

func TestSaveAndReadKey(t *testing.T) {
	s := newStore(t, nil)
	warn, err := s.SaveKey("  " + testKey + "\n")
	if err != nil || warn != "" {
		t.Fatalf("SaveKey: %q, %v", warn, err)
	}
	b, _ := os.ReadFile(s.KeyPath())
	if string(b) != testKey+"\n" {
		t.Errorf("file holds %q", b)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(s.KeyPath())
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("key file mode = %v; want 0600", fi.Mode().Perm())
		}
	}
	k, warns, err := s.ResolveKey()
	if err != nil || len(warns) != 0 {
		t.Fatalf("ResolveKey: %v %v", warns, err)
	}
	if k.Value() != testKey || k.Source != SourceFile || k.Path != s.KeyPath() {
		t.Errorf("got %#v (path %q)", k, k.Path)
	}
	// Overwrite with a new key.
	other := strings.Replace(testKey, "WXYZ", "QRST", 1)
	if _, err := s.SaveKey(other); err != nil {
		t.Fatal(err)
	}
	k, _, _ = s.StoredKey()
	if k.Value() != other {
		t.Error("second SaveKey did not replace the key")
	}
	entries, _ := os.ReadDir(s.Dir)
	if len(entries) != 1 {
		t.Errorf("folder has %d entries; want only api-key", len(entries))
	}
}

func TestSaveKeyRejectsBadKey(t *testing.T) {
	s := newStore(t, nil)
	if _, err := s.SaveKey("not a key"); err == nil {
		t.Fatal("saved a bad key")
	}
	if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("bad key still created the folder")
	}
}

func TestEnvOverridesFile(t *testing.T) {
	envKey := strings.Replace(testKey, "WXYZ", "ENVV", 1)
	s := newStore(t, map[string]string{EnvAPIKey: "  " + envKey + " "})
	if _, err := s.SaveKey(testKey); err != nil {
		t.Fatal(err)
	}
	k, _, err := s.ResolveKey()
	if err != nil || k.Value() != envKey || k.Source != SourceEnv || k.Path != "" {
		t.Errorf("got %#v, %v", k, err)
	}
	// StoredKey ignores the environment.
	k, _, _ = s.StoredKey()
	if k.Value() != testKey {
		t.Error("StoredKey used the environment")
	}
}

func TestBadEnvKey(t *testing.T) {
	s := newStore(t, map[string]string{EnvAPIKey: "oops not a key"})
	_, _, err := s.ResolveKey()
	if err == nil || !strings.Contains(err.Error(), EnvAPIKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestNoKey(t *testing.T) {
	s := newStore(t, nil)
	k, warns, err := s.ResolveKey()
	if err != nil || len(warns) != 0 || k.IsSet() || k.Source != SourceNone {
		t.Errorf("got %#v %v %v", k, warns, err)
	}
	if k.String() != "(none)" {
		t.Errorf("String = %q", k.String())
	}
}

func TestStoredKeyHandEdited(t *testing.T) {
	s := newStore(t, nil)
	writeFile(t, s.KeyPath(), "\uFEFF"+testKey+"\r\nmy work key\r\n")
	k, warns, err := s.StoredKey()
	if err != nil || k.Value() != testKey {
		t.Fatalf("got %v, %v", k, err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "first line") {
		t.Errorf("warnings = %v", warns)
	}
}

func TestStoredKeyDamaged(t *testing.T) {
	s := newStore(t, nil)
	writeFile(t, s.KeyPath(), "\n")
	_, _, err := s.StoredKey()
	var fe *FileError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), "featherlight setup") {
		t.Fatalf("err = %v", err)
	}
}

func TestStoredKeyIsFolder(t *testing.T) {
	s := newStore(t, nil)
	if err := os.MkdirAll(s.KeyPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.StoredKey(); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("err = %v", err)
	}
}

func TestLooseKeyFileIsTightened(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses folder ACLs, not mode bits")
	}
	s := newStore(t, nil)
	writeFile(t, s.KeyPath(), testKey+"\n")
	if err := os.Chmod(s.KeyPath(), 0o644); err != nil {
		t.Fatal(err)
	}
	k, warns, err := s.StoredKey()
	if err != nil || k.Value() != testKey {
		t.Fatalf("got %v %v", k, err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "now private") {
		t.Errorf("warnings = %v", warns)
	}
	fi, _ := os.Stat(s.KeyPath())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v; want 0600", fi.Mode().Perm())
	}
}

func TestWindowsSkipsModeCheck(t *testing.T) {
	s := newStore(t, nil)
	s.goos = "windows"
	if w := s.tightenKeyPerms(s.KeyPath(), 0o666); w != "" {
		t.Errorf("warning on windows: %q", w)
	}
}

func TestDeleteKey(t *testing.T) {
	s := newStore(t, nil)
	if had, err := s.DeleteKey(); had || err != nil {
		t.Errorf("delete with no key: %v %v", had, err)
	}
	if _, err := s.SaveKey(testKey); err != nil {
		t.Fatal(err)
	}
	if had, err := s.DeleteKey(); !had || err != nil {
		t.Errorf("delete: %v %v", had, err)
	}
	if k, _, _ := s.StoredKey(); k.IsSet() {
		t.Error("key still there after DeleteKey")
	}
}
