package version

import (
	"runtime"
	"strings"
	"testing"
)

func TestParseGoVersion(t *testing.T) {
	cases := []struct {
		in           string
		major, minor int
		ok           bool
	}{
		{"go1.20.14", 1, 20, true},
		{"go1.20", 1, 20, true},
		{"go1.24.7", 1, 24, true},
		{"go1.24rc1", 1, 24, true},
		{"go1.25.0 X:boringcrypto", 1, 25, true},
		{"go1.19.13", 1, 19, true},
		{"devel go1.26-abc", 0, 0, false},
		{"", 0, 0, false},
		{"go", 0, 0, false},
		{"gox.y", 0, 0, false},
	}
	for _, c := range cases {
		major, minor, ok := parseGoVersion(c.in)
		if ok != c.ok || major != c.major || minor != c.minor {
			t.Errorf("parseGoVersion(%q) = %d, %d, %v; want %d, %d, %v",
				c.in, major, minor, ok, c.major, c.minor, c.ok)
		}
	}
}

func TestFlavor(t *testing.T) {
	cases := map[string]string{
		"go1.20.14": "legacy",
		"go1.19":    "legacy",
		"go1.21.0":  "modern",
		"go1.24.7":  "modern",
		"weird":     "unknown",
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
