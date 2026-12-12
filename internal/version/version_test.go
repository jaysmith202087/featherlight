package version

import (
	"runtime"
	"strings"
	"testing"
)

func TestFlavor(t *testing.T) {
	cases := map[string]string{
		"go1.20.14":        "legacy",
		"go1.19":           "legacy",
		"go1.21.0":         "modern",
		"go1.24.7":         "modern",
		"go1.20rc1":        "legacy",
		"weird":            "unknown",
		"devel go1.28-abc": "unknown",
	}
	for in, want := range cases {
		if got := (Info{GoVersion: in}).Flavor(); got != want {
			t.Errorf("Flavor(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestStringFull(t *testing.T) {
	i := Info{
		Version: "v0.1.0", Commit: "abc1234", Date: "2026-12-17",
		GoVersion: "go1.20.14", OS: "windows", Arch: "386",
	}
	want := "featherlight v0.1.0 (abc1234, 2026-12-17) go1.20.14 windows/386 legacy"
	if got := i.String(); got != want {
		t.Errorf("String() = %q\nwant       %q", got, want)
	}
}

func TestStringMinimal(t *testing.T) {
	i := Info{Version: "dev", GoVersion: "go1.24.7", OS: "linux", Arch: "amd64"}
	want := "featherlight dev go1.24.7 linux/amd64 modern"
	if got := i.String(); got != want {
		t.Errorf("String() = %q; want %q", got, want)
	}
}

func TestStringUntaggedBuild(t *testing.T) {
	// `git describe --always` gives the commit as the version on an
	// untagged checkout; don't print it twice.
	i := Info{Version: "cc0f121", Commit: "cc0f121", Date: "2026-12-11",
		GoVersion: "go1.20.14", OS: "linux", Arch: "386"}
	want := "featherlight cc0f121 (2026-12-11) go1.20.14 linux/386 legacy"
	if got := i.String(); got != want {
		t.Errorf("String() = %q; want %q", got, want)
	}
}

func TestGetUsesRuntime(t *testing.T) {
	i := Get()
	if i.GoVersion != runtime.Version() || i.OS != runtime.GOOS || i.Arch != runtime.GOARCH {
		t.Fatalf("Get() = %+v; runtime mismatch", i)
	}
	if !strings.HasPrefix(i.String(), "featherlight ") {
		t.Fatalf("String() = %q", i.String())
	}
}

func TestSystems(t *testing.T) {
	cases := []struct {
		goVer, os, arch, want string
	}{
		{"go1.20.14", "windows", "386", "Windows 7 SP1, 8 and 8.1, 32-bit"},
		{"go1.27.5", "windows", "amd64", "Windows 10 and 11, 64-bit"},
		{"go1.20.14", "darwin", "amd64", "macOS 10.13 High Sierra to 12 Monterey, Intel"},
		{"go1.27.5", "darwin", "arm64", "macOS 13 Ventura and later, Apple Silicon"},
		{"go1.20.14", "linux", "amd64", ""}, // no legacy Linux build
		{"go1.27.5", "freebsd", "amd64", ""},
		{"devel", "linux", "amd64", ""},
	}
	for _, c := range cases {
		i := Info{GoVersion: c.goVer, OS: c.os, Arch: c.arch}
		if got := i.Systems(); got != c.want {
			t.Errorf("Systems(%s %s/%s) = %q; want %q", c.goVer, c.os, c.arch, got, c.want)
		}
	}
}

func TestNotice(t *testing.T) {
	if n := (Info{GoVersion: "go1.27.5", OS: "windows", Arch: "386"}).Notice(); n != "" {
		t.Errorf("modern build has notice %q", n)
	}
	win := (Info{GoVersion: "go1.20.14", OS: "windows", Arch: "386"}).Notice()
	if !strings.Contains(win, "security fixes") || !strings.Contains(win, "Windows 10") {
		t.Errorf("windows legacy notice = %q", win)
	}
	mac := (Info{GoVersion: "go1.20.14", OS: "darwin", Arch: "amd64"}).Notice()
	if !strings.Contains(mac, "macOS 13") {
		t.Errorf("mac legacy notice = %q", mac)
	}
}
