// Package version reports which build of Featherlight is running.
//
// Version, Commit and Date are plain variables so release builds can set
// them with the linker, for example:
//
//	go build -ldflags "-X github.com/jaysmith202087/featherlight/internal/version.Version=v0.1.0"
package version

import (
	"fmt"
	"runtime"
	"strings"
)

// These are overridden at build time with -ldflags "-X ...".
var (
	// Version is the release tag, such as "v0.1.0-alpha". "dev" means an
	// untagged local build.
	Version = "dev"
	// Commit is the short git commit the binary was built from.
	Commit = ""
	// Date is the build date in YYYY-MM-DD form.
	Date = ""
)

// Info describes one build of the program.
type Info struct {
	Version   string
	Commit    string
	Date      string
	GoVersion string
	OS        string
	Arch      string
}

// Get returns the build information for the running binary.
func Get() Info {
	return Info{
		Version:   Version,
		Commit:    Commit,
		Date:      Date,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

// Flavor reports whether the binary was built with the legacy toolchain
// (Go 1.20, which still runs on Windows 7/8 and macOS 10.13–10.14) or a
// modern one. It returns "legacy", "modern" or "unknown".
func (i Info) Flavor() string {
	major, minor, ok := parseGoVersion(i.GoVersion)
	if !ok {
		return "unknown"
	}
	if major == 1 && minor <= 20 {
		return "legacy"
	}
	return "modern"
}

// String renders a one-line description, for example:
//
//	featherlight v0.1.0 (abc1234, 2026-12-17) go1.20.14 windows/386 legacy
func (i Info) String() string {
	var b strings.Builder
	b.WriteString("featherlight ")
	b.WriteString(i.Version)
	var extra []string
	if i.Commit != "" && i.Commit != i.Version {
		extra = append(extra, i.Commit)
	}
	if i.Date != "" {
		extra = append(extra, i.Date)
	}
	if len(extra) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(extra, ", "))
	}
	fmt.Fprintf(&b, " %s %s/%s %s", i.GoVersion, i.OS, i.Arch, i.Flavor())
	return b.String()
}

// parseGoVersion turns "go1.20.14", "go1.24rc1" or "go1.24.7 X:boringcrypto"
// into major and minor numbers.
func parseGoVersion(v string) (major, minor int, ok bool) {
	v = strings.TrimPrefix(v, "go")
	if i := strings.IndexAny(v, " -+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, ok = leadingInt(parts[0])
	if !ok {
		return 0, 0, false
	}
	minor, ok = leadingInt(parts[1])
	if !ok {
		return 0, 0, false
	}
	return major, minor, true
}

// leadingInt parses the digits at the start of s ("24rc1" -> 24).
func leadingInt(s string) (int, bool) {
	n, digits := 0, 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
		digits++
		if digits > 6 {
			return 0, false
		}
	}
	return n, digits > 0
}
