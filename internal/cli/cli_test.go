package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jaysmith202087/featherlight/internal/version"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = RunEnv(Env{Args: args, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		Getenv: func(string) string { return "" }})
	return code, out.String(), errb.String()
}

func TestNoArgsShowsHelp(t *testing.T) {
	code, out, errOut := run()
	if code != ExitOK {
		t.Fatalf("exit = %d; want %d", code, ExitOK)
	}
	if !strings.Contains(out, "Usage:") || !strings.Contains(out, "version") {
		t.Fatalf("help output missing parts:\n%s", out)
	}
	if errOut != "" {
		t.Fatalf("unexpected stderr: %q", errOut)
	}
}

func TestHelpAliases(t *testing.T) {
	for _, a := range []string{"help", "-h", "--help", "-help"} {
		code, out, _ := run(a)
		if code != ExitOK || !strings.Contains(out, "Commands:") {
			t.Errorf("%s: exit %d, out %q", a, code, out)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	_, out, _ := run("help")
	for _, c := range commands() {
		if !strings.Contains(out, "  "+c.name) {
			t.Errorf("help does not list %q", c.name)
		}
	}
}

func TestVersion(t *testing.T) {
	for _, a := range []string{"version", "-v", "--version", "-version"} {
		code, out, _ := run(a)
		if code != ExitOK {
			t.Fatalf("%s: exit %d", a, code)
		}
		if !strings.HasPrefix(out, "featherlight ") || !strings.HasSuffix(out, "\n") {
			t.Fatalf("%s: output %q", a, out)
		}
	}
}

func TestPrintVersionLegacy(t *testing.T) {
	var b strings.Builder
	printVersion(&b, version.Info{Version: "v0.1.0", GoVersion: "go1.20.14", OS: "windows", Arch: "386"})
	want := "featherlight v0.1.0 go1.20.14 windows/386 legacy\n" +
		"Built for: Windows 7 SP1, 8 and 8.1, 32-bit\n\n" +
		"This is a legacy build made with Go 1.20, which no longer gets security fixes.\n" +
		"If this computer runs Windows 10 or later, download the modern build instead.\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestPrintVersionModern(t *testing.T) {
	var b strings.Builder
	printVersion(&b, version.Info{Version: "dev", GoVersion: "go1.27.5", OS: "linux", Arch: "arm"})
	want := "featherlight dev go1.27.5 linux/arm modern\n" +
		"Built for: Linux on 32-bit ARM, such as Raspberry Pi\n"
	if b.String() != want {
		t.Errorf("got %q want %q", b.String(), want)
	}
}

func TestVersionRejectsArgs(t *testing.T) {
	code, out, errOut := run("version", "extra")
	if code != ExitUsage {
		t.Fatalf("exit = %d; want %d", code, ExitUsage)
	}
	if out != "" || !strings.Contains(errOut, "no arguments") {
		t.Fatalf("stdout %q stderr %q", out, errOut)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, out, errOut := run("frobnicate")
	if code != ExitUsage {
		t.Fatalf("exit = %d; want %d", code, ExitUsage)
	}
	if out != "" {
		t.Fatalf("unexpected stdout %q", out)
	}
	if !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Fatalf("stderr %q", errOut)
	}
	if strings.Contains(errOut, "Did you mean") {
		t.Fatalf("no suggestion expected for a far-off name: %q", errOut)
	}
}

func TestUnknownCommandSuggests(t *testing.T) {
	_, _, errOut := run("verison")
	if !strings.Contains(errOut, `Did you mean "version"?`) {
		t.Fatalf("stderr %q", errOut)
	}
	_, _, errOut = run("HLEP")
	if !strings.Contains(errOut, `Did you mean "help"?`) {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestEditDistance(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "", 3},
		{"", "abc", 3},
		{"kitten", "sitting", 3},
		{"version", "verison", 2},
		{"héllo", "hello", 1},
	}
	for _, c := range cases {
		if got := editDistance(c.a, c.b); got != c.want {
			t.Errorf("editDistance(%q, %q) = %d; want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAliasesAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, c := range commands() {
		for _, n := range append([]string{c.name}, c.aliases...) {
			if prev, ok := seen[n]; ok {
				t.Errorf("%q used by both %q and %q", n, prev, c.name)
			}
			seen[n] = c.name
		}
	}
}
