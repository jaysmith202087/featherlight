package web

import (
	"errors"
	"os/exec"
	"runtime"
)

// errNoBrowser means there is no way to open a browser from here.
var errNoBrowser = errors.New("no browser found")

// OpenBrowser shows url in the user's default browser. It returns once the
// browser has been asked to start.
func OpenBrowser(url string, getenv func(string) string) error {
	args := browserCommand(runtime.GOOS, url, getenv, func(name string) bool {
		_, err := exec.LookPath(name)
		return err == nil
	})
	if args == nil {
		return errNoBrowser
	}
	cmd := exec.Command(args[0], args[1:]...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap it; the browser may run for hours
	return nil
}

// browserCommand returns the command that opens url, or nil.
func browserCommand(goos, url string, getenv func(string) string, have func(string) bool) []string {
	switch goos {
	case "windows":
		// Works from Windows 7 on, and unlike "cmd /c start" it doesn't
		// treat characters in the URL as special.
		return []string{"rundll32.exe", "url.dll,FileProtocolHandler", url}
	case "darwin":
		return []string{"open", url}
	}
	// Without a desktop (a text console, SSH) xdg-open may start a text
	// browser that fights over the terminal.
	if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
		return nil
	}
	for _, name := range []string{"xdg-open", "x-www-browser", "firefox", "chromium", "chromium-browser", "google-chrome"} {
		if have(name) {
			return []string{name, url}
		}
	}
	return nil
}
