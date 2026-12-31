package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/web"
)

// serve runs 'featherlight serve' and calls visit with the link once the
// browser would open, then presses Ctrl-C. browserErr is what opening the
// browser returns.
func (s *setupEnv) serve(t *testing.T, browserErr error, visit func(link string), args ...string) (int, string, string) {
	t.Helper()
	var out, errb lockedBuffer
	ints := &fakeInterrupts{}
	links := make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		done <- RunEnv(Env{
			Args: append([]string{"serve"}, args...), Stdout: &out, Stderr: &errb,
			Getenv:          func(k string) string { return s.env[k] },
			NewClient:       s.api.client,
			Now:             func() time.Time { return testNow },
			notifyInterrupt: ints.notify,
			openBrowser:     func(u string) error { links <- u; return browserErr },
		})
	}()
	select {
	case code := <-done:
		return code, out.String(), errb.String()
	case link := <-links:
		if visit != nil {
			visit(link)
		}
		ints.press(t)
	case <-time.After(10 * time.Second):
		t.Fatalf("serve didn't open a browser:\n%s%s", out.String(), errb.String())
	}
	select {
	case code := <-done:
		return code, out.String(), errb.String()
	case <-time.After(10 * time.Second):
		t.Fatal("Ctrl-C didn't stop serve")
	}
	return 0, "", ""
}

func getPage(t *testing.T, link string) string {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return string(b)
}

func TestServeOpensPageAndStopsOnCtrlC(t *testing.T) {
	s := newAskEnv(t)
	s.env[config.EnvAPIKey] = key1
	var page, link string
	code, out, errOut := s.serve(t, nil, func(l string) { link, page = l, getPage(t, l) }, "--port", "0")
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.HasPrefix(link, "http://127.0.0.1:") || !strings.Contains(out, "\n  "+link+"\n") {
		t.Errorf("link %q not shown in\n%s", link, out)
	}
	if !strings.Contains(out, "Stopped.") || strings.Contains(out, "No API key") || strings.Contains(out, "Couldn't open") {
		t.Errorf("output:\n%s", out)
	}
	if !strings.Contains(page, `name="message"`) || !strings.Contains(page, "Model: claude-") {
		t.Errorf("page:\n%s", page)
	}
	noLeak(t, out, errOut, page)
}

func TestServeWithoutKeyOrBrowser(t *testing.T) {
	s := newSetupEnv(t)
	var before, after string
	code, out, _ := s.serve(t, errors.New("none"), func(l string) {
		before = getPage(t, l)
		s.withKey(t, key1) // saved from another window
		after = getPage(t, l)
	}, "--port=0")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"No API key is set yet", "Couldn't open a browser"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if !strings.Contains(before, "No API key is set yet") || strings.Contains(before, `name="message"`) || !strings.Contains(after, `name="message"`) {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
	noLeak(t, out, before, after)
}

func TestServeNoBrowser(t *testing.T) {
	s := newSetupEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errb lockedBuffer
	code := RunEnv(Env{Args: []string{"serve", "--no-browser", "--port", "0"}, Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return s.env[k] }, Ctx: ctx,
		openBrowser: func(string) error { t.Error("opened a browser"); return nil }})
	if code != ExitOK || !strings.Contains(out.String(), "http://127.0.0.1:") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errb.String())
	}
}

func TestServeBusyPort(t *testing.T) {
	ln, err := web.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	code, out, errOut := newSetupEnv(t).serve(t, nil, nil, "--port", port)
	if code != ExitError || out != "" || !strings.Contains(errOut, "couldn't use port "+port+": ") || strings.Contains(errOut, "tcp4") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

// Without --port, a second copy moves to the next free port and says so.
func TestServeUsualPortTaken(t *testing.T) {
	if ln, err := web.Listen(web.DefaultPort); err == nil {
		defer ln.Close()
	}
	code, out, errOut := newSetupEnv(t).serve(t, nil, nil)
	if code != ExitOK || !strings.HasPrefix(out, "Port 8899 is busy") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

func TestServeUsage(t *testing.T) {
	for _, args := range [][]string{{"extra"}, {"--port", "70000"}, {"--port", "-1"}, {"--port", "x"}, {"--host", "0.0.0.0"}} {
		if code, out, errOut := newSetupEnv(t).serve(t, nil, nil, args...); code != ExitUsage || out != "" || errOut == "" {
			t.Errorf("%v: exit %d\n%s%s", args, code, out, errOut)
		}
	}
	code, _, help := newSetupEnv(t).serve(t, nil, nil, "--help")
	if code != ExitOK || !strings.Contains(help, "featherlight serve") {
		t.Errorf("help: exit %d\n%s", code, help)
	}
}
