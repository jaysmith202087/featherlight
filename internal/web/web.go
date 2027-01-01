// Package web is Featherlight's local web server: the page that lets people
// chat from a browser on the same laptop, however old the browser is.
//
// Anything that can open the page can spend the user's API credit and read
// their chats, so the server is closed by default:
//
//   - It only listens on a loopback address (127.0.0.1). Serve refuses
//     anything else.
//   - Each run makes a new random access code. The link printed in the
//     terminal carries it; opening the link trades the code for a session
//     cookie. Without the cookie everything but the stylesheet answers 403.
//   - Requests whose Host isn't this computer are refused, which stops DNS
//     rebinding (a web site pointing its own name at 127.0.0.1).
//   - Every POST needs the session's CSRF token, and an Origin or
//     Sec-Fetch-Site header, when the browser sends one, that says the form
//     came from this page. Old browsers don't know SameSite cookies, so the
//     token is what protects them. GET requests never change anything.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultPort is the port 'featherlight serve' uses unless told otherwise.
const DefaultPort = 8899

// portTries is how many ports from DefaultPort up Listen tries.
const portTries = 10

const (
	// maxForm caps the body of a POST.
	maxForm = 1 << 20
	// shutdownWait is how long a stopping server lets requests finish. Browsers hold
	// spare connections open, so this is often waited out in full.
	shutdownWait = time.Second

	codeField = "code" // the access code, in the link and the code form
	csrfField = "csrf" // the CSRF token, in every other form
)

// Status is what the page shows about Featherlight's settings.
type Status struct {
	KeySet  bool   // an API key is saved or in the environment
	Model   string // the model in use
	Problem string // the settings couldn't be read, in plain English
}

// Options configures a Server.
type Options struct {
	// Version is shown at the bottom of the page.
	Version string
	// Status is asked for the settings each time they are shown, so a key
	// saved from another window appears on the next reload. It must not
	// return the key.
	Status func() Status
	// Chat is the conversation the page shows. Required.
	Chat Chat
	// Log receives problems inside the server; nil discards them.
	Log io.Writer
}

// Server is the local web server for one run of 'featherlight serve'.
type Server struct {
	opts    Options
	code    string // access code, normalized
	session string // session cookie value
	csrf    string // CSRF token
	cookie  string // session cookie name
	routes  map[string]map[string]http.HandlerFunc

	reloads  atomic.Int64  // makes the address of each self-reload new
	sendWait time.Duration // see the constant; tests shorten it

	quitOnce sync.Once
	quit     chan struct{} // closed by the Stop button
}

// New makes a server with fresh random secrets.
func New(opts Options) (*Server, error) {
	if opts.Chat == nil {
		return nil, errors.New("web: no Chat given")
	}
	if opts.Status == nil {
		opts.Status = func() Status { return Status{} }
	}
	if opts.Log == nil {
		opts.Log = io.Discard
	}
	s := &Server{opts: opts, cookie: "featherlight", sendWait: sendWait, quit: make(chan struct{})}
	var err error
	if s.code, err = newCode(); err != nil {
		return nil, err
	}
	if s.session, err = newSecret(); err != nil {
		return nil, err
	}
	if s.csrf, err = newSecret(); err != nil {
		return nil, err
	}
	// Go 1.20's ServeMux can't match methods, so routes are a plain table.
	s.routes = map[string]map[string]http.HandlerFunc{
		"/":           {http.MethodGet: s.home},
		"/send":       {http.MethodPost: s.send},
		"/stop-reply": {http.MethodPost: s.stopReply},
		"/new":        {http.MethodPost: s.newChat},
		"/save":       {http.MethodPost: s.save},
		"/stop":       {http.MethodPost: s.stop},
	}
	return s, nil
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("couldn't make a random token: %v", err)
	}
	return hex.EncodeToString(b), nil
}

// codeAlphabet has 32 characters, without the look-alikes i, l, o and u.
const codeAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// newCode returns 12 random characters (60 bits): short enough to type into
// a browser by hand, and far too many to guess while the server runs.
func newCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("couldn't make a random access code: %v", err)
	}
	for i := range b {
		b[i] = codeAlphabet[b[i]&31]
	}
	return string(b), nil
}

// normalizeCode accepts a code as people type it: any case, with or without
// the dashes, and with the letters that look like 0 and 1.
func normalizeCode(s string) string {
	return strings.NewReplacer("-", "", " ", "", "o", "0", "i", "1", "l", "1").Replace(strings.ToLower(strings.TrimSpace(s)))
}

// Code returns the access code in groups of four.
func (s *Server) Code() string {
	return s.code[:4] + "-" + s.code[4:8] + "-" + s.code[8:]
}

// URL returns the link that opens the page served on addr, code included.
func (s *Server) URL(addr net.Addr) string {
	return "http://" + addr.String() + "/?" + codeField + "=" + s.Code()
}

// Listen opens a port on 127.0.0.1. A negative port means DefaultPort or,
// when that is taken, one of the next few; 0 means any free port.
func Listen(port int) (net.Listener, error) {
	if port >= 0 {
		return listen(port)
	}
	return listenFrom(DefaultPort)
}

func listenFrom(first int) (net.Listener, error) {
	var firstErr error
	for p := first; p < first+portTries; p++ {
		ln, err := listen(p)
		if err == nil {
			return ln, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return nil, firstErr
}

func listen(port int) (net.Listener, error) {
	// tcp4 and a literal address: "localhost" could resolve elsewhere.
	return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// Serve answers requests on ln until ctx is cancelled or the user presses
// Stop on the page; both return nil. It closes ln.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		ln.Close()
		return fmt.Errorf("refusing to listen on %s: only this computer may connect", ln.Addr())
	}
	// Browsers share cookies between ports of one host, so the name keeps
	// two running copies apart.
	s.cookie = "featherlight_" + strconv.Itoa(addr.Port)

	// No ReadTimeout or WriteTimeout: either would cut off a reply that takes
	// minutes to stream.
	srv := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          log.New(s.opts.Log, "featherlight: ", 0),
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case <-s.quit:
	}
	wait, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	if srv.Shutdown(wait) != nil {
		srv.Close()
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ServeHTTP checks every request before any page sees it.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setHeaders(w.Header())

	if !localHost(r.Host) {
		s.fail(w, http.StatusForbidden, "Wrong address",
			"Open Featherlight at the address shown in its window. It starts with http://127.0.0.1.")
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if r.URL.Path == "/favicon.ico" { // browsers ask by themselves
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == stylePath {
			style(w, r)
			return
		}
		if r.URL.Path == "/" && r.URL.RawQuery != "" && r.URL.Query().Has(codeField) {
			s.signIn(w, r, r.URL.Query().Get(codeField))
			return
		}
	case http.MethodPost:
		if !sameOrigin(r) {
			s.fail(w, http.StatusForbidden, "Request refused",
				"That request came from another web site, so Featherlight ignored it.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxForm)
		if err := r.ParseForm(); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				s.fail(w, http.StatusRequestEntityTooLarge, "Too much text", "That is more than Featherlight can take at once.")
				return
			}
			s.fail(w, http.StatusBadRequest, "Something went wrong", "The browser sent a form Featherlight couldn't read. Go back and try again.")
			return
		}
		if r.URL.Path == "/signin" {
			s.signIn(w, r, r.PostForm.Get(codeField))
			return
		}
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		s.fail(w, http.StatusMethodNotAllowed, "Request refused", "Featherlight doesn't answer that kind of request.")
		return
	}

	if !s.signedIn(r) {
		s.askCode(w, "")
		return
	}
	if r.Method == http.MethodPost && !equal(r.PostForm.Get(csrfField), s.csrf) {
		s.fail(w, http.StatusForbidden, "This page is out of date",
			"Go back, reload the page and try again.")
		return
	}

	methods, ok := s.routes[r.URL.Path]
	if !ok {
		s.fail(w, http.StatusNotFound, "Page not found", "There is nothing at this address.")
		return
	}
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	h, ok := methods[method]
	if !ok {
		allow := "GET, HEAD"
		if methods[http.MethodGet] == nil {
			allow = "POST"
		}
		w.Header().Set("Allow", allow)
		s.fail(w, http.StatusMethodNotAllowed, "Page not found", "This address can't be opened directly.")
		return
	}
	h(w, r)
}

// setHeaders sets the security headers every answer carries. Old browsers
// ignore the ones they don't know.
func setHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; "+
		"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	// Internet Explorer 8-11 otherwise shows "localhost", an intranet
	// address to it, the way Internet Explorer 7 would.
	h.Set("X-UA-Compatible", "IE=edge")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// Not no-referrer: that makes browsers send "Origin: null" with forms.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
}

// localHost reports whether a Host header names this computer. The port may
// differ from ours: an SSH tunnel changes it, and it plays no part in DNS
// rebinding.
func localHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost")
}

// sameOrigin reports whether nothing in r says that another site sent it.
// Old browsers send neither header; the CSRF token covers them.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Scheme == "http" && strings.EqualFold(u.Host, r.Host)
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *Server) signedIn(r *http.Request) bool {
	// A stale cookie from another path or run may come first, so look at
	// every cookie with our name.
	for _, c := range r.Cookies() {
		if c.Name == s.cookie && equal(c.Value, s.session) {
			return true
		}
	}
	return false
}

// signIn trades the access code for the session cookie, then sends the
// browser to the plain address so the code leaves the address bar.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, code string) {
	if !equal(normalizeCode(code), s.code) {
		if s.signedIn(r) {
			// An old link reopened in a browser that is already in.
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.askCode(w, "That code doesn't match. Each time Featherlight starts it makes a new one.")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookie,
		Value:    s.session,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	d := pageData{Title: "Featherlight", Status: s.opts.Status(), Chat: s.opts.Chat.View()}
	if d.Chat.Pending {
		// Without a different address each time, browsers only jump to
		// #latest instead of loading the page again.
		d.Refresh = "/?n=" + strconv.FormatInt(s.reloads.Add(1), 10) + "#latest"
	}
	s.render(w, http.StatusOK, "home", d)
}

// stop is the Stop button: it answers, then ends Serve.
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	note, ok := s.mayLeave(w, r, "/stop", "Stop Featherlight?")
	if !ok {
		return
	}
	w.Header().Set("Connection", "close")
	s.render(w, http.StatusOK, "message", pageData{
		Title: "Featherlight has stopped",
		Text:  strings.TrimSpace(note + " You can close this page. To use it again, run: featherlight serve"),
	})
	s.quitOnce.Do(func() { close(s.quit) })
}
