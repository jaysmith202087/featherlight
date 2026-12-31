package web

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const host = "127.0.0.1:8899"

func newServer(t *testing.T, st Status) *Server {
	t.Helper()
	s, err := New(Options{Version: "Featherlight test", Status: func() Status { return st }, Chat: &fakeChat{}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// send makes one request; headers come in name, value pairs. A "Host" pair
// replaces the Host.
func send(s *Server, method, target, form string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(form))
	r.Host = host
	if form != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			r.Host = headers[i+1]
			continue
		}
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func (s *Server) testCookie() string { return s.cookie + "=" + s.session }

func stopped(s *Server) bool {
	select {
	case <-s.quit:
		return true
	default:
		return false
	}
}

func TestSecretsDifferEachRun(t *testing.T) {
	a, b := newServer(t, Status{}), newServer(t, Status{})
	if a.code == b.code || a.session == b.session || a.csrf == b.csrf || a.session == a.csrf {
		t.Fatal("secrets repeat")
	}
	if !regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{4}(-[0-9a-hjkmnp-tv-z]{4}){2}$`).MatchString(a.Code()) {
		t.Errorf("code %q", a.Code())
	}
	if len(a.session) != 64 || len(a.csrf) != 64 {
		t.Errorf("short secrets: %d, %d", len(a.session), len(a.csrf))
	}
}

func TestNothingOpensWithoutTheCookie(t *testing.T) {
	s := newServer(t, Status{KeySet: true, Model: "secret-model"})
	for _, c := range [][]string{
		{"GET", "/"}, {"HEAD", "/"}, {"GET", "/nope"}, {"GET", "/stop"},
		{"GET", "/?code="}, {"GET", "/?code=aaaa-bbbb-cccc"},
		{"POST", "/stop", "csrf=" + s.csrf}, {"POST", "/signin", "code=wrong"},
		{"POST", "/send", "csrf=" + s.csrf + "&seq=1&message=hi"}, {"POST", "/save", "csrf=" + s.csrf},
		{"POST", "/new", "csrf=" + s.csrf + "&seq=1"}, {"POST", "/stop-reply", "csrf=" + s.csrf}, {"POST", "/signin", "x=1"},
		{"GET", "/", "", "Cookie", s.cookie + "=wrong"},
		{"GET", "/", "", "Cookie", s.cookie + "="},
		{"GET", "/", "", "Cookie", "other=" + s.session},
	} {
		form := ""
		if len(c) > 2 {
			form = c[2]
		}
		var h []string
		if len(c) > 3 {
			h = c[3:]
		}
		w := send(s, c[0], c[1], form, h...)
		if w.Code != 403 {
			t.Errorf("%v: status %d", c, w.Code)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%v: got a cookie", c)
		}
		for _, secret := range []string{s.code, s.Code(), s.session, s.csrf, "secret-model"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Errorf("%v: page gives away %q", c, secret)
			}
		}
	}
	if stopped(s) || len(s.opts.Chat.(*fakeChat).calls) != 0 {
		t.Fatal("did something without signing in")
	}
}

func TestSignIn(t *testing.T) {
	s := newServer(t, Status{KeySet: true, Model: "claude-x"})
	spaced := strings.ToUpper(strings.ReplaceAll(s.Code(), "-", " "))
	lookalikes := strings.NewReplacer("0", "O", "1", "l").Replace(s.code)
	for name, w := range map[string]*httptest.ResponseRecorder{
		"link":       send(s, "GET", "/?code="+s.Code(), ""),
		"form":       send(s, "POST", "/signin", "code="+s.code),
		"spaced":     send(s, "POST", "/signin", "code="+url.QueryEscape(" "+spaced)),
		"lookalikes": send(s, "POST", "/signin", "code="+lookalikes),
	} {
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
			t.Errorf("%s: status %d, Location %q", name, w.Code, w.Header().Get("Location"))
			continue
		}
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Value != s.session || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode || cs[0].Path != "/" {
			t.Errorf("%s: cookies %v", name, cs)
		}
	}
	w := send(s, "GET", "/", "", "Cookie", s.testCookie())
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Model: claude-x.") {
		t.Errorf("home: %d\n%s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), s.session) || strings.Contains(w.Body.String(), s.code) {
		t.Error("home shows the session or the code")
	}
	// A link from an earlier run, in a browser that is signed in to this one.
	w = send(s, "GET", "/?code=old", "", "Cookie", s.testCookie())
	if w.Code != http.StatusSeeOther {
		t.Errorf("old link while signed in: %d", w.Code)
	}
	// A leftover cookie of the same name must not hide the good one.
	w = send(s, "GET", "/", "", "Cookie", s.cookie+"=stale; "+s.testCookie())
	if w.Code != 200 {
		t.Errorf("stale and good cookie: %d", w.Code)
	}
}

func TestWrongHostIsRefused(t *testing.T) {
	s := newServer(t, Status{})
	for _, h := range []string{"", "evil.example", "evil.example:8899", "127.0.0.1.evil.example:8899",
		"localhost.evil.example", "192.168.1.5:8899", "0.0.0.0:8899", "127.0.0.1@evil.example"} {
		w := send(s, "GET", "/?code="+s.Code(), "", "Host", h, "Cookie", s.testCookie())
		if w.Code != 403 || len(w.Result().Cookies()) != 0 {
			t.Errorf("Host %q: status %d", h, w.Code)
		}
	}
	for _, h := range []string{"127.0.0.1", "127.0.0.1:9000", "localhost:8899", "LOCALHOST:8899"} {
		if w := send(s, "GET", "/", "", "Host", h, "Cookie", s.testCookie()); w.Code != 200 {
			t.Errorf("Host %q: status %d", h, w.Code)
		}
	}
}

func TestPostNeedsTokenAndOwnOrigin(t *testing.T) {
	for _, c := range []struct {
		name, form string
		headers    []string
		ok         bool
	}{
		{"no token", "x=1", nil, false},
		{"wrong token", "csrf=abc", nil, false},
		{"other site", "csrf=TOKEN", []string{"Origin", "http://evil.example"}, false},
		{"other port", "csrf=TOKEN", []string{"Origin", "http://127.0.0.1:3000"}, false},
		{"https", "csrf=TOKEN", []string{"Origin", "https://" + host}, false},
		{"null origin", "csrf=TOKEN", []string{"Origin", "null"}, false},
		{"cross-site", "csrf=TOKEN", []string{"Sec-Fetch-Site", "cross-site"}, false},
		{"same-site", "csrf=TOKEN", []string{"Sec-Fetch-Site", "same-site"}, false},
		{"old browser", "csrf=TOKEN", nil, true},
		{"new browser", "csrf=TOKEN", []string{"Origin", "http://" + host, "Sec-Fetch-Site", "same-origin"}, true},
	} {
		s := newServer(t, Status{})
		h := append([]string{"Cookie", s.testCookie()}, c.headers...)
		w := send(s, "POST", "/stop", strings.Replace(c.form, "TOKEN", s.csrf, 1), h...)
		if (w.Code == 200) != c.ok || stopped(s) != c.ok {
			t.Errorf("%s: status %d, stopped %v", c.name, w.Code, stopped(s))
		}
	}
	// The token doesn't count in the address, where it could leak.
	s := newServer(t, Status{})
	if w := send(s, "POST", "/stop?csrf="+s.csrf, "x=1", "Cookie", s.testCookie()); w.Code != 403 {
		t.Errorf("token in the query: %d", w.Code)
	}
}

func TestOddRequests(t *testing.T) {
	s := newServer(t, Status{})
	in := []string{"Cookie", s.testCookie()}
	for _, c := range []struct {
		method, path, form string
		want               int
	}{
		{"GET", "/stop", "", 405},
		{"POST", "/", "csrf=" + s.csrf, 405},
		{"GET", "/nope", "", 404},
		{"GET", "/favicon.ico", "", 404},
		{"PUT", "/", "", 405},
		{"OPTIONS", "/", "", 405},
		{"POST", "/stop", "csrf=" + s.csrf + "&x=" + strings.Repeat("a", maxForm), 413},
		{"POST", "/stop", "csrf=%zz", 400},
	} {
		w := send(s, c.method, c.path, c.form, in...)
		if w.Code != c.want {
			t.Errorf("%s %s: status %d, want %d", c.method, c.path, w.Code, c.want)
		}
		if w.Code == 405 && w.Header().Get("Allow") == "" {
			t.Errorf("%s %s: no Allow header", c.method, c.path)
		}
	}
	if stopped(s) {
		t.Error("stopped")
	}
}

func TestEveryAnswerHasSecurityHeaders(t *testing.T) {
	s := newServer(t, Status{})
	for _, w := range []*httptest.ResponseRecorder{
		send(s, "GET", "/", ""),
		send(s, "GET", "/", "", "Cookie", s.testCookie()),
		send(s, "GET", "/", "", "Host", "evil.example"),
		send(s, "GET", "/?code="+s.Code(), ""),
		send(s, "GET", "/favicon.ico", ""),
	} {
		h := w.Header()
		if h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "same-origin" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("status %d: headers %v", w.Code, h)
		}
		for name := range h {
			if strings.HasPrefix(name, "Access-Control-") {
				t.Errorf("CORS header %s", name)
			}
		}
	}
}

func TestHomeShowsSettings(t *testing.T) {
	for _, c := range []struct {
		st   Status
		want string
	}{
		{Status{}, "No API key is set yet."},
		{Status{KeySet: true, Model: "claude-x"}, "Model: claude-x."},
		{Status{Problem: `bad <script>alert(1)</script>`}, "bad &lt;script&gt;alert(1)&lt;/script&gt;"},
	} {
		s := newServer(t, c.st)
		body := send(s, "GET", "/", "", "Cookie", s.testCookie()).Body.String()
		if !strings.Contains(body, c.want) || strings.Contains(body, "<script") {
			t.Errorf("%+v: want %q in\n%s", c.st, c.want, body)
		}
	}
}

// Internet Explorer hides error pages of 512 bytes or less.
func TestErrorPagesAreLongEnoughForIE(t *testing.T) {
	s := newServer(t, Status{})
	for _, w := range []*httptest.ResponseRecorder{
		send(s, "GET", "/", ""),
		send(s, "GET", "/nope", "", "Cookie", s.testCookie()),
		send(s, "GET", "/", "", "Host", "x"),
	} {
		if w.Body.Len() <= 512 {
			t.Errorf("status %d: only %d bytes", w.Code, w.Body.Len())
		}
	}
}

func TestListen(t *testing.T) {
	a, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	addr := a.Addr().(*net.TCPAddr)
	if addr.IP.String() != "127.0.0.1" {
		t.Errorf("listening on %s", addr)
	}
	if b, err := Listen(addr.Port); err == nil {
		b.Close()
		t.Error("a busy port was given out twice")
	}
	b, err := listenFrom(addr.Port)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if p := b.Addr().(*net.TCPAddr).Port; p <= addr.Port || p >= addr.Port+portTries {
		t.Errorf("busy port %d, moved to %d", addr.Port, p)
	}
}

func TestServeRefusesOtherAddresses(t *testing.T) {
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Skip(err)
	}
	if err := newServer(t, Status{}).Serve(context.Background(), ln); err == nil {
		t.Fatal("served on 0.0.0.0")
	}
	if _, err := ln.Accept(); err == nil {
		t.Error("the listener was left open")
	}
}

// start serves s for real and returns its link and the result of Serve.
func start(t *testing.T, ctx context.Context, s *Server) (string, <-chan error) {
	t.Helper()
	ln, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	link := s.URL(ln.Addr())
	go func() { done <- s.Serve(ctx, ln) }()
	return link, done
}

func waitDone(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server didn't stop")
	}
}

// The whole visit, as a browser with cookies makes it: open the link, get
// the page, press Stop, read the goodbye page.
func TestVisit(t *testing.T) {
	s := newServer(t, Status{KeySet: true})
	link, done := start(t, context.Background(), s)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Transport: &http.Transport{}}
	read := func(resp *http.Response, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("status %d\n%s", resp.StatusCode, b)
		}
		if strings.Contains(resp.Request.URL.String(), "code") {
			t.Errorf("the code stayed in the address: %s", resp.Request.URL)
		}
		return string(b)
	}
	page := read(c.Get(link))
	m := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no token in the page:\n%s", page)
	}
	base := link[:strings.Index(link, "/?")]
	bye := read(c.PostForm(base+"/stop", url.Values{"csrf": {m[1]}}))
	if !strings.Contains(bye, "has stopped") {
		t.Errorf("goodbye page:\n%s", bye)
	}
	waitDone(t, done)
	if _, err := c.Get(base); err == nil {
		t.Error("still answering after Stop")
	}
}

func TestCancelStopsEvenWithOpenConnections(t *testing.T) {
	s := newServer(t, Status{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	link, done := start(t, ctx, s)
	u, _ := url.Parse(link)
	// A browser's spare connection that never sends anything.
	idle, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	// A very old client: HTTP/1.0 with a Host header.
	old, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	fmt.Fprintf(old, "GET / HTTP/1.0\r\nHost: %s\r\n\r\n", u.Host)
	resp, err := http.ReadResponse(bufio.NewReader(old), nil)
	if err != nil || resp.StatusCode != 403 {
		t.Fatalf("HTTP/1.0: %v %v", resp, err)
	}
	cancel()
	waitDone(t, done)
}

func TestTwoCopiesUseDifferentCookies(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a, b := newServer(t, Status{}), newServer(t, Status{})
	la, da := start(t, ctx, a)
	lb, db := start(t, ctx, b)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Transport: &http.Transport{}}
	for _, l := range []string{la, lb, strings.Split(la, "?")[0], strings.Split(lb, "?")[0]} {
		resp, err := c.Get(l)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("%s: %d", l, resp.StatusCode)
		}
	}
	cancel()
	waitDone(t, da)
	waitDone(t, db)
}

func TestLogNeverHoldsSecrets(t *testing.T) {
	var log bytes.Buffer
	s, err := New(Options{Log: &log, Chat: &fakeChat{}})
	if err != nil {
		t.Fatal(err)
	}
	s.render(httptest.NewRecorder(), 200, "no-such-page", pageData{})
	if !strings.Contains(log.String(), "couldn't make the page") {
		t.Errorf("log: %q", log.String())
	}
	for _, x := range []string{s.code, s.session, s.csrf} {
		if strings.Contains(log.String(), x) {
			t.Error("secret in the log")
		}
	}
}
