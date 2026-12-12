// Package toolchain describes Featherlight's two build toolchains and the
// release target matrix.
//
// Featherlight ships two flavors of every desktop binary:
//
//   - legacy, built with Go 1.20, the last Go release that runs on
//     Windows 7/8.1 and macOS 10.13–10.14 (and, because modern Go needs
//     macOS 13, the build for macOS 10.15–12 too);
//   - modern, built with current Go, for everything newer.
//
// The pinned versions live in toolchains.env at the repository root. This
// package parses that file and holds the single list of release targets, so
// the Makefile, the quality gate, CI and the version command can be checked
// against one source of truth (see the tests).
package toolchain

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Flavor is the kind of toolchain a binary is built with.
type Flavor string

// The two flavors.
const (
	Legacy Flavor = "legacy"
	Modern Flavor = "modern"
)

// LegacyMinor is the Go 1.x minor version legacy builds must use. Go 1.21
// dropped Windows 7/8 and macOS 10.13/10.14.
const LegacyMinor = 20

// Target is one release binary.
type Target struct {
	OS     string // GOOS
	Arch   string // GOARCH
	Flavor Flavor
	// Env holds extra build variables, such as GOARM=6 so the 32-bit ARM
	// build also runs on a Raspberry Pi Zero/1, or GO386=softfloat so the
	// 32-bit x86 builds run on CPUs without SSE2 (Pentium III, Athlon XP).
	Env []string
	// Systems says in plain words which computers the binary is for.
	Systems string
}

// Targets returns every release binary, modern first, in a stable order.
// The quality gate builds all of these on every change.
func Targets() []Target {
	soft := []string{"GO386=softfloat"}
	return []Target{
		{OS: "windows", Arch: "386", Flavor: Modern, Env: soft, Systems: "Windows 10 and 11, 32-bit"},
		{OS: "windows", Arch: "amd64", Flavor: Modern, Systems: "Windows 10 and 11, 64-bit"},
		{OS: "darwin", Arch: "amd64", Flavor: Modern, Systems: "macOS 13 Ventura and later, Intel"},
		{OS: "darwin", Arch: "arm64", Flavor: Modern, Systems: "macOS 13 Ventura and later, Apple Silicon"},
		{OS: "linux", Arch: "386", Flavor: Modern, Env: soft, Systems: "Linux 32-bit PCs (kernel 3.2 or later)"},
		{OS: "linux", Arch: "amd64", Flavor: Modern, Systems: "Linux 64-bit PCs (kernel 3.2 or later)"},
		{OS: "linux", Arch: "arm", Flavor: Modern, Env: []string{"GOARM=6"}, Systems: "Linux on 32-bit ARM, such as Raspberry Pi"},
		{OS: "linux", Arch: "arm64", Flavor: Modern, Systems: "Linux on 64-bit ARM"},
		{OS: "windows", Arch: "386", Flavor: Legacy, Env: soft, Systems: "Windows 7 SP1, 8 and 8.1, 32-bit"},
		{OS: "windows", Arch: "amd64", Flavor: Legacy, Systems: "Windows 7 SP1, 8 and 8.1, 64-bit"},
		{OS: "darwin", Arch: "amd64", Flavor: Legacy, Systems: "macOS 10.13 High Sierra to 12 Monterey, Intel"},
		{OS: "darwin", Arch: "arm64", Flavor: Legacy, Systems: "macOS 11 Big Sur and 12 Monterey, Apple Silicon"},
	}
}

// TargetsFor returns the targets of one flavor, in Targets order.
func TargetsFor(f Flavor) []Target {
	var out []Target
	for _, t := range Targets() {
		if t.Flavor == f {
			out = append(out, t)
		}
	}
	return out
}

// Lookup finds the target for an OS, architecture and flavor.
func Lookup(goos, goarch string, f Flavor) (Target, bool) {
	for _, t := range Targets() {
		if t.OS == goos && t.Arch == goarch && t.Flavor == f {
			return t, true
		}
	}
	return Target{}, false
}

// Platform returns "os/arch", the form Go and the Makefile use.
func (t Target) Platform() string { return t.OS + "/" + t.Arch }

// BinaryName is the release file name, for example
// "featherlight-windows-386-legacy.exe" or "featherlight-linux-arm".
func (t Target) BinaryName() string {
	name := "featherlight-" + t.OS + "-" + t.Arch
	if t.Flavor == Legacy {
		name += "-legacy"
	}
	if t.OS == "windows" {
		name += ".exe"
	}
	return name
}

// Pins are the exact Go versions each flavor is built with, such as
// "1.20.14" (no "go" prefix).
type Pins struct {
	Legacy string
	Modern string
}

// ParsePins reads toolchains.env: KEY=VALUE lines, blank lines and # comments.
// It requires GO_LEGACY_VERSION and GO_MODERN_VERSION and validates them.
func ParsePins(r io.Reader) (Pins, error) {
	var p Pins
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			return Pins{}, fmt.Errorf("toolchains.env line %d: want KEY=VALUE, got %q", line, s)
		}
		key, val := strings.TrimSpace(s[:eq]), strings.TrimSpace(s[eq+1:])
		switch key {
		case "GO_LEGACY_VERSION":
			p.Legacy = val
		case "GO_MODERN_VERSION":
			p.Modern = val
		default:
			return Pins{}, fmt.Errorf("toolchains.env line %d: unknown key %q", line, key)
		}
	}
	if err := sc.Err(); err != nil {
		return Pins{}, err
	}
	return p, p.Validate()
}

// Validate checks that both pins are exact releases (X.Y.Z), that the legacy
// pin is a Go 1.20 release and that the modern pin is newer.
func (p Pins) Validate() error {
	if p.Legacy == "" || p.Modern == "" {
		return fmt.Errorf("toolchains.env must set GO_LEGACY_VERSION and GO_MODERN_VERSION")
	}
	l, err := ParseVersion(p.Legacy)
	if err != nil || l.Patch < 0 {
		return fmt.Errorf("legacy pin %q is not an exact release like 1.20.14", p.Legacy)
	}
	m, err := ParseVersion(p.Modern)
	if err != nil || m.Patch < 0 {
		return fmt.Errorf("modern pin %q is not an exact release like 1.27.5", p.Modern)
	}
	if l.Major != 1 || l.Minor != LegacyMinor {
		return fmt.Errorf("legacy pin %s must be a Go 1.%d release: Go 1.%d dropped Windows 7/8 and macOS 10.13", p.Legacy, LegacyMinor, LegacyMinor+1)
	}
	if !l.Less(m) || m.Minor <= LegacyMinor {
		return fmt.Errorf("modern pin %s must be newer than Go 1.%d", p.Modern, LegacyMinor)
	}
	return nil
}

// For returns the pinned version for a flavor.
func (p Pins) For(f Flavor) string {
	if f == Legacy {
		return p.Legacy
	}
	return p.Modern
}

// Version is a parsed Go release number. Patch is -1 when the version has
// none, as in "1.21" or "go1.24rc1"; Pre holds a pre-release suffix such as
// "rc1".
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseVersion accepts "1.20.14", "go1.20.14", "go1.24rc1" and
// "go1.24.7 X:boringcrypto".
func ParseVersion(s string) (Version, error) {
	orig := s
	s = strings.TrimPrefix(strings.TrimSpace(s), "go")
	if i := strings.IndexAny(s, " +"); i >= 0 {
		s = s[:i]
	}
	v := Version{Patch: -1}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("bad Go version %q", orig)
	}
	var err error
	if v.Major, err = strconv.Atoi(parts[0]); err != nil {
		return Version{}, fmt.Errorf("bad Go version %q", orig)
	}
	last := parts[len(parts)-1]
	digits := len(last) - len(strings.TrimLeft(last, "0123456789"))
	if digits == 0 {
		return Version{}, fmt.Errorf("bad Go version %q", orig)
	}
	v.Pre = last[digits:]
	parts[len(parts)-1] = last[:digits]
	if v.Minor, err = strconv.Atoi(parts[1]); err != nil {
		return Version{}, fmt.Errorf("bad Go version %q", orig)
	}
	if len(parts) == 3 {
		if v.Patch, err = strconv.Atoi(parts[2]); err != nil {
			return Version{}, fmt.Errorf("bad Go version %q", orig)
		}
	}
	if v.Pre != "" && !isPre(v.Pre) {
		return Version{}, fmt.Errorf("bad Go version %q", orig)
	}
	return v, nil
}

func isPre(s string) bool {
	for _, p := range []string{"rc", "beta"} {
		if strings.HasPrefix(s, p) {
			if _, err := strconv.Atoi(s[len(p):]); err == nil {
				return true
			}
		}
	}
	return false
}

// Less reports whether v is an earlier release than w. Pre-releases sort
// before the release they lead up to (1.24rc1 < 1.24 = 1.24.0).
func (v Version) Less(w Version) bool {
	if v.Major != w.Major {
		return v.Major < w.Major
	}
	if v.Minor != w.Minor {
		return v.Minor < w.Minor
	}
	if (v.Pre == "") != (w.Pre == "") {
		return v.Pre != ""
	}
	if v.Pre != w.Pre {
		return preLess(v.Pre, w.Pre)
	}
	return patch(v) < patch(w)
}

func patch(v Version) int {
	if v.Patch < 0 {
		return 0
	}
	return v.Patch
}

func preLess(a, b string) bool {
	rank := func(s string) (int, int) {
		for i, p := range []string{"beta", "rc"} {
			if strings.HasPrefix(s, p) {
				n, _ := strconv.Atoi(s[len(p):])
				return i, n
			}
		}
		return -1, 0
	}
	ak, an := rank(a)
	bk, bn := rank(b)
	if ak != bk {
		return ak < bk
	}
	return an < bn
}

// FlavorOf reports which flavor a Go version (such as runtime.Version())
// produces: Go 1.20 and older is legacy, anything newer modern.
func FlavorOf(goVersion string) (Flavor, bool) {
	v, err := ParseVersion(goVersion)
	if err != nil {
		return "", false
	}
	if v.Major == 1 && v.Minor <= LegacyMinor {
		return Legacy, true
	}
	return Modern, true
}

// Platforms lists the "os/arch" pairs of the given targets, sorted.
func Platforms(ts []Target) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Platform())
	}
	sort.Strings(out)
	return out
}
