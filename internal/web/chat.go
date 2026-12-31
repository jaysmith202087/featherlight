package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Chat is the conversation behind the page. It outlives any one request:
// a reply goes on arriving when the browser is closed, and the next page
// shows it. All methods may be called at the same time.
type Chat interface {
	// View returns what the page shows now.
	View() View
	// Send sends text as the next message. seq is View.Seq as the page
	// with the form had it, and overCap confirms sending past the spending
	// cap (see View.OverCap).
	//
	// It returns false, and does nothing, when the conversation has moved on
	// since that page was made, so the text isn't sent into a conversation
	// the user isn't looking at. The same message arriving twice (a
	// double click) counts as sent, once. Problems show up in the next View.
	//
	// done is closed when the reply is complete; it is nil when there is
	// nothing to wait for.
	Send(seq int, text string, overCap bool) (done <-chan struct{}, ok bool)
	// StopReply ends the reply being written, keeping what has arrived.
	StopReply()
	// New starts an empty conversation, stopping a reply that is being
	// written, and shows note (if any) with it. A stale seq is ignored.
	New(seq int, note string)
	// Save saves the conversation, stopping a reply that is being written.
	// ok is whether that worked and note says where it went, if there was
	// anything to save; the next View shows the note or the problem too.
	Save() (note string, ok bool)
}

// View is what the page shows of a conversation.
type View struct {
	// Seq changes whenever a message is sent or a new chat is started.
	Seq      int
	Messages []Message
	// Pending is set while Claude is replying. The last message is then
	// the user's, Partial is the reply so far, and Waiting says why nothing
	// is coming if a request is being tried again.
	Pending bool
	Partial string
	Waiting string
	// Draft goes in the message box: text that couldn't be sent.
	Draft string
	// Problem is why, in plain English; Notes are less important remarks.
	Problem string
	Notes   []string
	// OverCap is set when Draft is held back because the spending cap is
	// reached; sending it again confirms.
	OverCap bool
	// Unsaved is set when the conversation would be lost by leaving it.
	Unsaved bool
	// CanSave is set when there is something Save would write.
	CanSave bool
}

// Message is one turn of the conversation.
type Message struct {
	FromUser bool
	Text     string
}

const (
	// sendWait is how long the answer to a sent message waits for the reply,
	// so short ones appear at once. After that the page reloads itself every
	// 3 seconds until the reply is complete.
	sendWait = 2 * time.Second
	// latest is where the browser jumps to: the newest exchange.
	latest = "/#latest"
)

// showChat sends the browser back to the conversation.
func showChat(w http.ResponseWriter, r *http.Request) {
	// 303 turns the POST into a GET, so reloading never sends twice.
	http.Redirect(w, r, latest, http.StatusSeeOther)
}

// send is the message form.
func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	text := cleanText(r.PostForm.Get("message"))
	if text == "" {
		showChat(w, r)
		return
	}
	done, ok := s.opts.Chat.Send(formSeq(r), text, r.PostForm.Get("overcap") != "")
	if !ok {
		s.render(w, http.StatusConflict, "moved", pageData{
			Title: "Your message wasn't sent",
			Chat:  View{Seq: s.opts.Chat.View().Seq, Draft: text},
		})
		return
	}
	if done != nil {
		t := time.NewTimer(s.sendWait)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
		case <-r.Context().Done(): // the reply goes on without the browser
		}
	}
	showChat(w, r)
}

func (s *Server) stopReply(w http.ResponseWriter, r *http.Request) {
	s.opts.Chat.StopReply()
	showChat(w, r)
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	s.opts.Chat.Save()
	http.Redirect(w, r, "/#notes", http.StatusSeeOther)
}

func (s *Server) newChat(w http.ResponseWriter, r *http.Request) {
	if note, ok := s.mayLeave(w, r, "/new", "Start a new chat?"); ok {
		s.opts.Chat.New(formSeq(r), note)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// mayLeave reports whether the conversation can be dropped: it is saved, or
// the user pressed one of the buttons of the page that asks. Otherwise it
// has answered the request, with that page or with the problem. note says where
// the conversation was saved, if it was just now.
func (s *Server) mayLeave(w http.ResponseWriter, r *http.Request, action, title string) (note string, ok bool) {
	v := s.opts.Chat.View()
	switch {
	case !v.Unsaved || r.PostForm.Get("discard") != "":
		return "", true
	case r.PostForm.Get("save") != "":
		if note, ok = s.opts.Chat.Save(); ok {
			return note, true
		}
		http.Redirect(w, r, "/#notes", http.StatusSeeOther) // the problem is shown there
		return "", false
	}
	s.render(w, http.StatusOK, "leave", pageData{Title: title, Action: action, Chat: v})
	return "", false
}

// formSeq reads the hidden seq field; a missing one never matches.
func formSeq(r *http.Request) int {
	n, err := strconv.Atoi(r.PostForm.Get("seq"))
	if err != nil {
		return -1
	}
	return n
}

// cleanText tidies what a browser sends from a text box: "\r\n" line ends,
// and bytes that aren't UTF-8 from one that ignored the page's encoding.
func cleanText(s string) string {
	s = strings.ToValidUTF8(s, string(utf8.RuneError))
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
}

// textHTML shows plain text as it was written: line breaks and runs of
// spaces (code, lists) survive without any CSS. Everything is escaped.
func textHTML(s string) template.HTML {
	var b strings.Builder
	b.Grow(len(s) + len(s)/8)
	space := true // at the start of a line or after a space
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString("<br>\n")
			space = true
			continue
		case r == '\t':
			b.WriteString("&nbsp;&nbsp;&nbsp; ")
			space = true
			continue
		case r == ' ' && space:
			b.WriteString("&nbsp;")
			space = false // so a long run can still wrap
			continue
		case r == ' ':
			b.WriteByte(' ')
			space = true
			continue
		case r < 0x20 || r >= 0x7f && r < 0xa0:
			continue // control characters
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&#34;")
		case r == '\'':
			b.WriteString("&#39;")
		default:
			b.WriteRune(r)
		}
		space = false
	}
	return template.HTML(b.String())
}
