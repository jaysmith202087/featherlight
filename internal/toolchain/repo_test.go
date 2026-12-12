package toolchain

// These tests keep every place that names a toolchain or a target in step
// with toolchains.env and Targets(): go.mod, the Makefile, the quality gate
// and CI. They read files from the repository, two folders up.

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

func repoPins(t *testing.T) Pins {
	t.Helper()
	p, err := ParsePins(strings.NewReader(repoFile(t, "toolchains.env")))
	if err != nil {
		t.Fatalf("toolchains.env: %v", err)
	}
	return p
}

func TestRepoPinsValid(t *testing.T) { repoPins(t) }

// go.mod's go line must stay at the legacy minor version: a higher one would
// stop Go 1.20 from building the module.
func TestRepoGoModDirective(t *testing.T) {
	m := regexp.MustCompile(`(?m)^go\s+(\S+)\s*$`).FindStringSubmatch(repoFile(t, "go.mod"))
	if m == nil {
		t.Fatal("go.mod has no go line")
	}
	if m[1] != "1.20" {
		t.Errorf("go.mod says go %s; it must stay go 1.20 so the legacy toolchain can build it", m[1])
	}
	if strings.Contains(repoFile(t, "go.mod"), "\ntoolchain ") {
		t.Error("go.mod must not have a toolchain line; versions are pinned in toolchains.env")
	}
}

// platformList finds `NAME := a/b c/d \` (Makefile) or `NAME="a/b c/d"`
// (shell) and returns its sorted os/arch words.
func platformList(t *testing.T, file, text, name string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?m)^` + name + `\s*:?=\s*"?((?:[^"\n\\]|\\\n)*)"?`)
	m := re.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("%s: no %s list", file, name)
	}
	words := strings.Fields(strings.ReplaceAll(m[1], "\\\n", " "))
	sort.Strings(words)
	return words
}

func TestRepoTargetListsMatch(t *testing.T) {
	for _, file := range []string{"Makefile", "scripts/gate.sh"} {
		text := repoFile(t, file)
		for name, f := range map[string]Flavor{"MODERN_TARGETS": Modern, "LEGACY_TARGETS": Legacy} {
			got := platformList(t, file, text, name)
			want := Platforms(TargetsFor(f))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s = %v, want %v (internal/toolchain.Targets)", file, name, got, want)
			}
		}
		for _, env := range []string{"GO386=softfloat", "GOARM=6", "GOTOOLCHAIN"} {
			if !strings.Contains(text, env) {
				t.Errorf("%s does not set %s", file, env)
			}
		}
	}
}

func TestRepoScriptsReadPins(t *testing.T) {
	if !strings.Contains(repoFile(t, "Makefile"), "include toolchains.env") {
		t.Error("Makefile must include toolchains.env")
	}
	for _, f := range []string{"scripts/gate.sh", "scripts/setup-go.sh"} {
		if !strings.Contains(repoFile(t, f), "toolchains.env") {
			t.Errorf("%s must read toolchains.env", f)
		}
	}
}

// CI must take its Go versions from toolchains.env, never hard-code them,
// and must build both flavors.
func TestRepoCIUsesPins(t *testing.T) {
	ci := repoFile(t, ".github/workflows/ci.yml")
	if !strings.Contains(ci, "toolchains.env") {
		t.Error("ci.yml does not read toolchains.env")
	}
	if m := regexp.MustCompile(`go-version:\s*['"]?1\.\d+`).FindString(ci); m != "" {
		t.Errorf("ci.yml hard-codes a Go version (%s); read it from toolchains.env", m)
	}
	for _, want := range []string{"SKIP_LEGACY=1", "SKIP_MODERN=1", "STRICT_TOOLCHAINS=1"} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml should run the gate with %s", want)
		}
	}
}
