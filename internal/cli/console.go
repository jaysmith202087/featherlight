package cli

import (
	"os"
	"runtime"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/term"
)

// Environment variables that control colors. NO_COLOR is the convention
// from https://no-color.org: any non-empty value turns colors off.
const (
	envColor   = "FEATHERLIGHT_COLOR"
	envNoColor = "NO_COLOR"
)

// Color modes, for FEATHERLIGHT_COLOR and the "color" setting.
const (
	colorAuto   = "auto"
	colorAlways = "always"
	colorNever  = "never"
)

// SGR color codes. Only the eight basic colors are used, as every terminal
// that does colors has them, and the ones chosen read on dark and light
// backgrounds alike.
const (
	sgrYou    = "1;32" // bold green
	sgrClaude = "1;35" // bold magenta
	sgrError  = "31"   // red
	sgrNote   = "2"    // dim (plain where unsupported)
)

// console says how to print to one output stream.
type console struct {
	color   bool            // ANSI colors are understood
	canShow func(rune) bool // which characters can be drawn; nil: all
}

// paint wraps s in a color when the console has colors.
func (c console) paint(sgr, s string) string {
	if !c.color || s == "" {
		return s
	}
	return "\x1b[" + sgr + "m" + s + "\x1b[0m"
}

// colorChoice is the color mode in force and where it came from.
type colorChoice struct {
	mode   string // colorAuto, colorAlways or colorNever
	source string // for 'setup --show'
}

// chooseColor works out the color mode from the environment and the saved
// setting (env vars win, so a one-off "NO_COLOR=1 featherlight" works).
func chooseColor(getenv func(string) string, setting string) colorChoice {
	if m, ok := parseColorMode(getenv(envColor)); ok {
		return colorChoice{m, envColor}
	}
	if getenv(envNoColor) != "" {
		return colorChoice{colorNever, envNoColor}
	}
	if m, ok := parseColorMode(setting); ok {
		return colorChoice{m, "settings"}
	}
	return colorChoice{colorAuto, "default"}
}

func parseColorMode(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto":
		return colorAuto, true
	case "always", "on", "yes", "1", "true":
		return colorAlways, true
	case "never", "off", "no", "0", "false", "none":
		return colorNever, true
	}
	return "", false
}

// terminalColors reports whether an "auto" color mode should use colors on
// a terminal, given the environment and whether the terminal accepted ANSI
// sequences (Windows 10+ does after term.EnableANSI; Windows 7 doesn't).
func terminalColors(getenv func(string) string, goos string, ansiOK bool) bool {
	t := getenv("TERM")
	if t == "dumb" {
		return false
	}
	if goos == "windows" {
		// ANSICON and ConEmu add ANSI colors to the Windows 7 console.
		return ansiOK || getenv("ANSICON") != "" || strings.EqualFold(getenv("ConEmuANSI"), "ON")
	}
	return ansiOK && t != ""
}

// openConsole sets up one output stream: it decides on colors (turning on
// the Windows console's ANSI support when needed) and on the characters the
// terminal can draw. The returned function undoes any console change.
func openConsole(env Env, w interface{}, choice colorChoice) (console, func()) {
	nothing := func() {}
	if env.forceConsole != nil {
		return *env.forceConsole, nothing
	}
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return console{color: choice.mode == colorAlways}, nothing
	}
	c := console{}
	if env.Getenv("WT_SESSION") == "" {
		// Windows Terminal draws everything; the classic console doesn't.
		c.canShow = term.CanShow(f)
	}
	if choice.mode == colorNever {
		return c, nothing
	}
	restore, err := term.EnableANSI(f)
	if err != nil {
		restore = nothing
	}
	if choice.mode == colorAlways || terminalColors(env.Getenv, runtime.GOOS, err == nil) {
		c.color = true
		return c, restore
	}
	restore()
	return c, nothing
}

// describeColors explains the color mode and whether this window gets
// colors, for 'setup --show'.
func describeColors(env Env, choice colorChoice) string {
	from := ""
	switch choice.source {
	case envColor, envNoColor:
		from = " (set by " + choice.source + ")"
	case "settings":
		from = " (from the settings file)"
	}
	c, restore := openConsole(env, env.Stdout, choice)
	restore()
	switch {
	case c.color:
		return choice.mode + from + ", on in this window"
	case choice.mode == colorNever:
		return choice.mode + from
	}
	return choice.mode + from + ", off in this window (output isn't a terminal, or the console has no colors, as on Windows 7 and 8)"
}
