package web

import (
	"strings"
	"testing"
)

func TestBrowserCommand(t *testing.T) {
	const u = "http://127.0.0.1:8899/?code=aaaa-bbbb-cccc"
	for _, c := range []struct {
		goos, env, have, want string
	}{
		{"windows", "", "", "rundll32.exe url.dll,FileProtocolHandler " + u},
		{"darwin", "", "", "open " + u},
		{"linux", "DISPLAY", "firefox xdg-open", "xdg-open " + u},
		{"linux", "WAYLAND_DISPLAY", "firefox", "firefox " + u},
		{"linux", "DISPLAY", "", ""},
		{"linux", "", "xdg-open", ""}, // text console or SSH
	} {
		got := browserCommand(c.goos, u,
			func(k string) string {
				if k == c.env {
					return ":0"
				}
				return ""
			},
			func(name string) bool { return strings.Contains(" "+c.have+" ", " "+name+" ") })
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s %s [%s]: got %q, want %q", c.goos, c.env, c.have, got, c.want)
		}
	}
}
