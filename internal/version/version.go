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

	"github.com/jaysmith202087/featherlight/internal/toolchain"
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
// (Go 1.20, which still runs on Windows 7/8.1 and macOS 10.13–10.14) or a
// modern one. It returns "legacy", "modern" or "unknown".
func (i Info) Flavor() string {
	f, ok := toolchain.FlavorOf(i.GoVersion)
	if !ok {
		return "unknown"
	}
	return string(f)
}

// Systems says in plain words which computers this build is meant for, such
// as "Windows 7 SP1, 8 and 8.1, 32-bit". It is empty for a build that is not
// one of the release targets (for example a local build on FreeBSD).
func (i Info) Systems() string {
	t, ok := toolchain.Lookup(i.OS, i.Arch, toolchain.Flavor(i.Flavor()))
	if !ok {
		return ""
	}
	return t.Systems
}

// Notice returns a warning to show with the version of a legacy build, or ""
// for a modern one. Go 1.20 no longer receives security fixes, so people who
// can run the modern build should switch.
func (i Info) Notice() string {
	if i.Flavor() != string(toolchain.Legacy) {
		return ""
	}
	newer := "a newer system"
	switch i.OS {
	case "windows":
		newer = "Windows 10 or later"
	case "darwin":
		newer = "macOS 13 or later"
	}
	return "This is a legacy build made with Go 1.20, which no longer gets security fixes.\n" +
		"If this computer runs " + newer + ", download the modern build instead."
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
