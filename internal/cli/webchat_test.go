package cli

import (
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/web"
)

// visitor uses the page as a browser without JavaScript does: it only
// follows what the page offers.
type visitor struct {
	t    *testing.T
	c    *http.Client
	base string
	page string // the page being shown
	code int
}

func visit(t *testing.T, link string) *visitor {
	jar, _ := cookiejar.New(nil)
	v := &visitor{t: t, c: &http.Client{Jar: jar, Transport: &http.Transport{DisableKeepAlives: true}}, base: link[:strings.Index(link, "/?")]}
	v.show(v.c.Get(link))
	return v
}

func (v *visitor) show(resp *http.Response, err error) {
	v.t.Helper()
	if err != nil {
		v.t.Error(err)
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	v.page, v.code = string(b), resp.StatusCode
}

func (v *visitor) reload() { v.t.Helper(); v.show(v.c.Get(v.base + "/")) }

var hidden = regexp.MustCompile(`type="hidden" name="(\w+)" value="([^"]*)"`)

// submit presses a button of the form with the given action, with the
// form's hidden fields and the extra ones.
func (v *visitor) submit(action string, extra ...string) {
	v.t.Helper()
	resp, err := v.post(v.page, action, extra...)
	v.show(resp, err)
}

func (v *visitor) post(page, action string, extra ...string) (*http.Response, error) {
	v.t.Helper()
	i := strings.Index(page, `action="`+action+`"`)
	if i < 0 {
		v.t.Errorf("no form for %s in\n%s", action, page)
		return v.c.Get(v.base + "/")
	}
	form := page[i:]
	form = form[:strings.Index(form, "</form>")]
	f := url.Values{}
	for _, m := range hidden.FindAllStringSubmatch(form, -1) {
		f.Set(m[1], m[2])
	}
	for i := 0; i < len(extra); i += 2 {
		f.Set(extra[i], extra[i+1])
	}
	return v.c.PostForm(v.base+action, f)
}

// say sends a message and follows the page's reloads until the reply ended.
func (v *visitor) say(text string) {
	v.t.Helper()
	v.submit("/send", "message", text)
	v.settle()
}

func (v *visitor) settle() {
	v.t.Helper()
	for i := 0; strings.Contains(v.page, `http-equiv="refresh"`); i++ {
		if i > 500 {
			v.t.Fatal("the reply never ended")
		}
		time.Sleep(10 * time.Millisecond)
		v.reload()
	}
}

func (v *visitor) want(texts ...string) {
	v.t.Helper()
	page := html.UnescapeString(v.page)
	for _, s := range texts {
		if !strings.Contains(page, s) {
			v.t.Errorf("no %q in\n%s", s, page)
		}
	}
}

func (v *visitor) wantNot(texts ...string) {
	v.t.Helper()
	page := html.UnescapeString(v.page)
	for _, s := range texts {
		if strings.Contains(page, s) {
			v.t.Errorf("unwanted %q in\n%s", s, page)
		}
	}
}

// box is what the message box holds.
func (v *visitor) box() string {
	m := regexp.MustCompile(`(?s)<textarea[^>]*>\n(.*?)</textarea>`).FindStringSubmatch(v.page)
	if m == nil {
		v.t.Errorf("no message box in\n%s", v.page)
		return ""
	}
	return html.UnescapeString(m[1])
}

func (s *setupEnv) web(t *testing.T, use func(v *visitor)) (string, string) {
	t.Helper()
	code, out, errOut := s.serve(t, nil, func(l string) { use(visit(t, l)) }, "--port", "0")
	if code != ExitOK {
		t.Errorf("exit %d: %s", code, errOut)
	}
	return out, errOut
}

func (s *setupEnv) saved(t *testing.T) []*chats.Chat {
	t.Helper()
	l, err := chats.List(s.store(t).ChatsDir())
	if err != nil {
		t.Fatal(err)
	}
	var out []*chats.Chat
	for _, e := range l {
		c, err := chats.Load(e.Path)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func messages(body map[string]interface{}) int { return len(body["messages"].([]interface{})) }

func TestWebChatConversation(t *testing.T) {
	s := newAskEnv(t)
	out, errOut := s.web(t, func(v *visitor) {
		v.say("Hello\r\n<b>there</b>")
		v.want("Hello<br>", "<b>there</b>", "Hello! Old laptops still work", "Second line.", "Tokens: 12 in, 21 out, about $")
		if v.box() != "" {
			t.Errorf("box %q", v.box())
		}
		v.say("And again?")
		if n := messages(s.api.lastBody(t)); n != 3 {
			t.Errorf("second request has %d messages", n)
		}
		v.submit("/save")
		v.want(`Saved as "2026-12-18 1200 Hello" in `)
		v.wantNot("Save this chat")
		v.submit("/new") // saved, so it doesn't ask
		v.wantNot("And again?", "New chat")
		v.say("Fresh")
		if n := messages(s.api.lastBody(t)); n != 1 {
			t.Errorf("a new chat sent %d messages", n)
		}
		noLeak(t, v.page)
		v.wantNot(askKey)
	})
	if errOut != "" || !strings.Contains(out, "The chat on the page wasn't saved") {
		t.Errorf("window:\n%s%s", out, errOut)
	}
	l := s.saved(t)
	if len(l) != 1 || len(l[0].Messages) != 4 || l[0].Messages[0].Content[0].Text != "Hello\n<b>there</b>" {
		t.Errorf("saved: %+v", l)
	}
}

func TestWebChatDoubleClickSendsOnce(t *testing.T) {
	s := newAskEnv(t)
	s.web(t, func(v *visitor) {
		first := v.page
		v.say("Hi")
		resp, err := v.post(first, "/send", "message", "Hi")
		v.show(resp, err)
		if v.code != 200 || s.api.messageCount() != 1 {
			t.Errorf("status %d, %d requests", v.code, s.api.messageCount())
		}
		// Another text from the same old page is held, with a way to send it.
		resp, err = v.post(first, "/send", "message", "Something else")
		v.show(resp, err)
		if v.code != 409 || v.box() != "Something else" || s.api.messageCount() != 1 {
			t.Errorf("status %d, %d requests\n%s", v.code, s.api.messageCount(), v.page)
		}
		v.say(v.box())
		if s.api.messageCount() != 2 {
			t.Error("couldn't send it from there")
		}
	})
}

func TestWebChatStopReply(t *testing.T) {
	s := newAskEnv(t)
	s.api.blockMessages, s.api.blocked = 1, make(chan struct{}, 2)
	s.web(t, func(v *visitor) {
		v.submit("/send", "message", "Long one")
		<-s.api.blocked
		for i := 0; i < 500 && !strings.Contains(v.page, "still writing"); i++ {
			time.Sleep(10 * time.Millisecond)
			v.reload()
		}
		v.want("Hello", "Claude is still writing", "Stop this reply")
		v.submit("/stop-reply")
		v.want("Hello", "Stopped. Claude will remember")
		if v.box() != "" {
			t.Errorf("box %q", v.box())
		}
		// Stopped before any text: the message comes back.
		s.api.mu.Lock()
		s.api.blockStart = 1
		s.api.mu.Unlock()
		v.submit("/send", "message", "Never mind")
		<-s.api.blocked
		v.want("Waiting for Claude")
		v.submit("/stop-reply")
		if v.box() != "Never mind" {
			t.Errorf("box %q", v.box())
		}
		v.wantNot("<p>Never mind</p>")
	})
}

func TestWebChatFailedMessageComesBack(t *testing.T) {
	s := newAskEnv(t)
	s.web(t, func(v *visitor) {
		s.api.mu.Lock()
		s.api.failMessages = 1
		s.api.mu.Unlock()
		v.say("Try me")
		v.want("Claude is very busy right now", "press Send to try again")
		if v.box() != "Try me" {
			t.Errorf("box %q", v.box())
		}
		v.say(v.box())
		v.want("Hello! Old laptops")
		v.wantNot("very busy")
	})
	if n := messages(s.api.lastBody(t)); n != 1 {
		t.Errorf("the failed message was kept: %d messages", n)
	}
}

func TestWebChatRetries(t *testing.T) {
	s := newAskEnv(t)
	s.api.attempts, s.api.failMessages = 3, 1
	s.api.refuseCache = true
	s.web(t, func(v *visitor) {
		v.say("Hi")
		v.want("Hello! Old laptops")
		v.say("More")
	})
	// 529, refused caching, sent without, then no caching at once.
	if n := s.api.messageCount(); n != 4 {
		t.Errorf("%d requests", n)
	}
}

func TestWebChatCutReplyIsNotKept(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_cut.sse"
	s.web(t, func(v *visitor) {
		v.say("Hi")
		v.want("Part of a reply had arrived")
		if v.box() != "Hi" {
			t.Errorf("box %q", v.box())
		}
	})
}

func TestWebChatKeyRemovedAndAdded(t *testing.T) {
	s := newSetupEnv(t)
	s.web(t, func(v *visitor) {
		v.want("No API key is set yet")
		v.wantNot("<textarea")
		s.withKey(t, key1)
		v.reload()
		page := v.page
		s.run("", "--forget-key")
		resp, err := v.post(page, "/send", "message", "Kept?")
		v.show(resp, err)
		s.withKey(t, key2) // the text is still there afterwards
		v.reload()
		if v.box() != "Kept?" {
			t.Errorf("box %q", v.box())
		}
		v.say(v.box())
		v.want("Hello! Old laptops")
		noLeak(t, v.page)
	})
}

func TestWebChatSpendingCap(t *testing.T) {
	s := newAskEnv(t)
	s.web(t, func(v *visitor) {
		v.say("One")
		s.setCap(t, 0.00001)
		v.say("Two")
		v.want("spending cap", "Send anyway")
		if v.box() != "Two" || s.api.messageCount() != 1 {
			t.Errorf("box %q, %d requests", v.box(), s.api.messageCount())
		}
		v.say("Two")
		v.say("Three")
		if s.api.messageCount() != 3 {
			t.Errorf("%d requests", s.api.messageCount())
		}
	})
}

func TestWebChatNewAsksFirst(t *testing.T) {
	s := newAskEnv(t)
	s.web(t, func(v *visitor) {
		v.say("Keep me")
		v.submit("/new")
		v.want("This chat isn't saved")
		v.submit("/new", "save", "Save it first")
		v.want(`Saved as "2026-12-18 1200 Keep me"`)
		v.wantNot("Hello! Old laptops")
		v.say("Drop me")
		v.submit("/new")
		v.submit("/new", "discard", "x")
		v.wantNot("Drop me", "Saved as")
	})
	if l := s.saved(t); len(l) != 1 || l[0].Title != "Keep me" {
		t.Errorf("saved: %+v", l)
	}
}

// With autosave on, Ctrl-C in the window keeps even a half-written reply.
func TestWebChatAutosave(t *testing.T) {
	s := newAskEnv(t)
	if code, _, e := s.run("", "--autosave", "on"); code != ExitOK {
		t.Fatal(e)
	}
	s.api.blockMessages, s.api.blocked = 1, make(chan struct{}, 1)
	out, errOut := s.web(t, func(v *visitor) {
		v.submit("/send", "message", "Half")
		<-s.api.blocked
		for i := 0; i < 500 && !strings.Contains(v.page, "still writing"); i++ {
			time.Sleep(10 * time.Millisecond)
			v.reload()
		}
	})
	if strings.Contains(out, "wasn't saved") || errOut != "" {
		t.Errorf("window:\n%s%s", out, errOut)
	}
	l := s.saved(t)
	if len(l) != 1 || len(l[0].Messages) != 2 || l[0].Messages[1].Content[0].Text != "Hello" {
		t.Errorf("saved: %+v", l)
	}
}

// Pages, sends and stops at once must not trip over each other (run with
// -race in CI).
func TestWebChatConcurrentUse(t *testing.T) {
	s := newAskEnv(t)
	var errb lockedBuffer
	var w web.Chat = newWebChat(Env{Stderr: &errb, Getenv: func(k string) string { return s.env[k] },
		NewClient: s.api.client, Now: func() time.Time { return testNow }}, s.store(t))
	done := make(chan struct{})
	for g := 0; g < 4; g++ {
		go func(g int) {
			defer func() { done <- struct{}{} }()
			for i := 0; i < 15; i++ {
				v := w.View()
				switch {
				case g == 0 && i%5 == 4:
					w.New(v.Seq, "")
				case g == 1 && i%3 == 2:
					w.StopReply()
				case g == 2 && i%7 == 6:
					w.Save()
				default:
					if ch, _ := w.Send(v.Seq, strings.Repeat("x", g+1), false); ch != nil {
						<-ch
					}
				}
			}
		}(g)
	}
	for g := 0; g < 4; g++ {
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("stuck")
		}
	}
	for i, m := range w.View().Messages {
		if m.FromUser != (i%2 == 0) {
			t.Fatalf("message %d is out of turn", i)
		}
	}
}
