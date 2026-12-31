package web

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeChat is a Chat that records what it was asked to do.
type fakeChat struct {
	view     View
	calls    []string
	done     chan struct{}
	stale    bool
	saveFail bool
}

func (f *fakeChat) View() View { return f.view }
func (f *fakeChat) Send(seq int, text string, overCap bool) (<-chan struct{}, bool) {
	f.calls = append(f.calls, fmt.Sprintf("send %d %q %v", seq, text, overCap))
	return f.done, !f.stale
}
func (f *fakeChat) StopReply() { f.calls = append(f.calls, "stop") }
func (f *fakeChat) New(seq int, note string) {
	f.calls = append(f.calls, fmt.Sprintf("new %d %q", seq, note))
}
func (f *fakeChat) Save() (string, bool) {
	f.calls = append(f.calls, "save")
	return "Saved as x.", !f.saveFail
}

func chatServer(t *testing.T, f *fakeChat) *Server {
	t.Helper()
	s := newServer(t, Status{KeySet: true, Model: "claude-x"})
	s.opts.Chat = f
	s.sendWait = 20 * time.Millisecond
	return s
}

func (s *Server) testGet() string {
	return send(s, "GET", "/", "", "Cookie", s.testCookie()).Body.String()
}

// post submits a form of the page; fields come in name, value pairs.
func post(s *Server, path string, fields ...string) *httptest.ResponseRecorder {
	v := url.Values{"csrf": {s.csrf}}
	for i := 0; i < len(fields); i += 2 {
		v.Set(fields[i], fields[i+1])
	}
	return send(s, "POST", path, v.Encode(), "Cookie", s.testCookie())
}

func redirected(t *testing.T, w *httptest.ResponseRecorder, to string) {
	t.Helper()
	if w.Code != 303 || w.Header().Get("Location") != to {
		t.Errorf("status %d, Location %q; want 303 to %s\n%s", w.Code, w.Header().Get("Location"), to, w.Body)
	}
}

func wantCalls(t *testing.T, f *fakeChat, want ...string) {
	t.Helper()
	if strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %q, want %q", f.calls, want)
	}
	f.calls = nil
}

func TestChatPage(t *testing.T) {
	f := &fakeChat{view: View{Seq: 7, CanSave: true, Notes: []string{"a <note>"}, Messages: []Message{
		{true, "old question"}, {false, "old answer"},
		{true, "if a < b:\n    say \"hi\""}, {false, "<script>alert(1)</script> & <img src=x onerror=y>"},
	}}}
	page := chatServer(t, f).testGet()
	for _, want := range []string{
		"if a &lt; b:<br>\n&nbsp; &nbsp; say &#34;hi&#34;",
		"&lt;script&gt;alert(1)&lt;/script&gt; &amp; &lt;img src=x onerror=y&gt;",
		`name="seq" value="7"`, "a &lt;note&gt;", `action="/send"`, `action="/save"`, `action="/new"`, "Model: claude-x.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(page, "<script") || strings.Contains(page, "<img") || strings.Contains(page, `http-equiv="refresh"`) {
		t.Error("markup got through, or an idle page reloads itself")
	}
	if strings.Count(page, `id="latest"`) != 1 || strings.Index(page, `id="latest"`) < strings.Index(page, "old answer") {
		t.Error("the anchor isn't at the newest question")
	}
	if t.Failed() {
		t.Log(page)
	}
}

func TestPageWhileClaudeIsWriting(t *testing.T) {
	f := &fakeChat{view: View{Seq: 2, Pending: true, Messages: []Message{{true, "question"}}}}
	s, last := chatServer(t, f), ""
	for _, c := range []struct{ partial, waiting, want string }{
		{"", "", "Waiting for Claude."},
		{"", "Claude is busy. Trying again.", "Claude is busy. Trying again."},
		{"So far <b>", "", "So far &lt;b&gt;"},
	} {
		f.view.Partial, f.view.Waiting = c.partial, c.waiting
		page := s.testGet()
		// The address must change, or browsers don't reload it.
		m := regexp.MustCompile(`<meta http-equiv="refresh" content="3; url=(/\?n=\d+#latest)">`).FindStringSubmatch(page)
		if m == nil || m[1] == last {
			t.Errorf("refresh: %q after %q", m, last)
		} else {
			last = m[1]
		}
		if !strings.Contains(page, c.want) ||
			!strings.Contains(page, `action="/stop-reply"`) {
			t.Errorf("%+v:\n%s", c, page)
		}
		// Reloading would wipe a half-typed message.
		if strings.Contains(page, "<textarea") {
			t.Error("a message box on a page that reloads itself")
		}
	}
}

func TestSend(t *testing.T) {
	f := &fakeChat{}
	s := chatServer(t, f)
	redirected(t, post(s, "/send", "seq", "3", "message", " one\r\n  two\xff \r\n"), "/#latest")
	wantCalls(t, f, `send 3 "one\n  two�" false`)
	redirected(t, post(s, "/send", "seq", "x", "message", "a", "overcap", "1"), "/#latest")
	wantCalls(t, f, `send -1 "a" true`)
	redirected(t, post(s, "/send", "seq", "3", "message", " \r\n "), "/#latest")
	wantCalls(t, f)

	// A slow reply: the page comes after sendWait. A quick one: at once.
	f.done = make(chan struct{})
	redirected(t, post(s, "/send", "message", "slow"), "/#latest")
	s.sendWait = time.Hour
	close(f.done)
	redirected(t, post(s, "/send", "message", "quick"), "/#latest")
}

// A message from an out-of-date page isn't sent, and isn't lost.
func TestSendFromOldPage(t *testing.T) {
	f := &fakeChat{stale: true, view: View{Seq: 9, Pending: true}}
	w := post(chatServer(t, f), "/send", "seq", "3", "message", "</textarea>mine")
	body := w.Body.String()
	if w.Code != 409 || !strings.Contains(body, "\n&lt;/textarea&gt;mine</textarea>") ||
		!strings.Contains(body, `name="seq" value="9"`) || strings.Contains(body, "http-equiv=\"refresh\"") {
		t.Errorf("status %d\n%s", w.Code, body)
	}
}

func TestProblemsAndDraft(t *testing.T) {
	f := &fakeChat{view: View{Draft: "my <text>", Problem: "No net.\n  Details: x"}}
	s := chatServer(t, f)
	page := s.testGet()
	if !strings.Contains(page, ">\nmy &lt;text&gt;</textarea>") || !strings.Contains(page, "No net.<br>") || strings.Contains(page, "overcap") {
		t.Errorf("page:\n%s", page)
	}
	f.view.OverCap = true
	if page = s.testGet(); !strings.Contains(page, `name="overcap" value="1"`) || !strings.Contains(page, "Send anyway") {
		t.Errorf("over the cap:\n%s", page)
	}
}

func TestSaveAndStopReply(t *testing.T) {
	f := &fakeChat{}
	s := chatServer(t, f)
	redirected(t, post(s, "/save"), "/#notes")
	redirected(t, post(s, "/stop-reply"), "/#latest")
	wantCalls(t, f, "save", "stop")
}

// New chat and Stop ask first when the chat would be lost.
func TestLeavingAnUnsavedChat(t *testing.T) {
	f := &fakeChat{view: View{Seq: 4}}
	s := chatServer(t, f)
	redirected(t, post(s, "/new", "seq", "4"), "/")
	wantCalls(t, f, `new 4 ""`)

	f.view.Unsaved = true
	for _, path := range []string{"/new", "/stop"} {
		w := post(s, path, "seq", "4")
		if b := w.Body.String(); w.Code != 200 || !strings.Contains(b, "isn&#39;t saved") && !strings.Contains(b, "isn't saved") || !strings.Contains(b, `action="`+path+`"`) {
			t.Errorf("%s: status %d\n%s", path, w.Code, b)
		}
	}
	f.saveFail = true
	redirected(t, post(s, "/new", "seq", "4", "save", "x"), "/#notes")
	redirected(t, post(s, "/stop", "save", "x"), "/#notes")
	wantCalls(t, f, "save", "save")
	if stopped(s) {
		t.Fatal("stopped although the chat couldn't be saved")
	}
	f.saveFail = false
	redirected(t, post(s, "/new", "seq", "4", "save", "x"), "/")
	redirected(t, post(s, "/new", "seq", "4", "discard", "x"), "/")
	wantCalls(t, f, "save", `new 4 "Saved as x."`, `new 4 ""`)
	if w := post(s, "/stop", "save", "x"); !stopped(s) || !strings.Contains(w.Body.String(), "Saved as x. You can close") {
		t.Errorf("stop after saving:\n%s", w.Body)
	}
}

func TestTextHTML(t *testing.T) {
	for in, want := range map[string]string{
		"a b  c":           "a b &nbsp;c",
		"x\n  y\n\tz":      "x<br>\n&nbsp; y<br>\n&nbsp;&nbsp;&nbsp; z",
		"\x1b[1mé 👋\u009b": "[1mé 👋",
		`<a href="'&">`:    "&lt;a href=&#34;&#39;&amp;&#34;&gt;",
	} {
		if got := string(textHTML(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	// Room to wrap: no unbroken run of non-breaking spaces.
	if strings.Contains(string(textHTML(strings.Repeat(" ", 50))), "&nbsp;&nbsp;") {
		t.Error("a long run of spaces can't wrap")
	}
}

func TestLongChatPageIsReasonable(t *testing.T) {
	f := &fakeChat{}
	for i := 0; i < 200; i++ {
		f.view.Messages = append(f.view.Messages, Message{i%2 == 0, "message " + strconv.Itoa(i)})
	}
	if n := len(chatServer(t, f).testGet()); n > 30<<10 {
		t.Errorf("200 short messages take %d bytes", n)
	}
}
