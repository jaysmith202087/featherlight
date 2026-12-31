package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/models"
	"github.com/jaysmith202087/featherlight/internal/web"
)

// webChat is the conversation behind the web page (web.Chat). It keeps its
// state in a chat, so history, trimming, costs and saving work as they do in
// the terminal; what differs is that replies are written in the background
// and that anything to tell the user waits for the next page.
type webChat struct {
	mu    sync.Mutex
	c     *chat
	store *config.Store
	key   string // the key c.sess.client was made with

	seq int
	// The last message accepted, to recognise a double click.
	lastSeq  int
	lastText string

	// While a reply is being written:
	cancel  context.CancelFunc // nil when there is none
	done    chan struct{}      // closed when the last reply ended
	partial strings.Builder
	waiting string

	draft   string
	problem string
	notes   []string
	overCap bool // draft is held back by the spending cap
}

func newWebChat(env Env, store *config.Store) *webChat {
	return &webChat{seq: 1, store: store, c: &chat{env: env, sess: session{store: store}, in: &chatInput{}}}
}

// settings reads the key and settings again before each message, so changes
// made in another window count. The error is worded for the page.
func (w *webChat) settings() error {
	key, _, err := w.store.ResolveKey()
	if err != nil {
		return err
	}
	if !key.IsSet() {
		return errors.New("No API key is set. In a command window, run 'featherlight setup', then send your message again.")
	}
	cfg, err := w.store.Load()
	if err != nil {
		return fmt.Errorf("Your settings couldn't be read: %w", err)
	}
	s := &w.c.sess
	if s.client == nil || key.Value() != w.key {
		s.client, w.key = w.c.env.newClient(key.Value()), key.Value()
	}
	cat, _ := models.LoadCache(w.store) // a missing list gives the default
	s.model = models.Resolve(cfg.Model, cat)
	s.maxTokens = cfg.MaxTokens
	if s.maxTokens <= 0 {
		s.maxTokens = config.DefaultMaxTokens
	}
	s.autosave, s.showCost = cfg.Autosave, !cfg.HideCost
	s.budget, s.budgetSet = cfg.Budget(), cfg.ContextBudget
	s.cache = !cfg.NoPromptCache && !w.c.cacheBroken

	m := newMeter(w.c.env, w.store, cfg)
	if old := s.meter; old != nil {
		m.saveFailed = old.saveFailed
		if old.cap == m.cap {
			m.level = old.level
		} else {
			w.c.capOK = false
		}
	}
	m.startMonth()
	s.meter = m
	return nil
}

// Send implements web.Chat.
func (w *webChat) Send(seq int, text string, overCap bool) (<-chan struct{}, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if seq == w.lastSeq && text == w.lastText {
		return w.done, true
	}
	if w.cancel != nil || seq != w.seq {
		return nil, false
	}
	w.clearNotes()
	if err := w.settings(); err != nil {
		w.draft, w.problem = text, err.Error()
		return nil, true
	}
	c := w.c
	if c.sess.meter.overCap() && !c.capOK {
		if !overCap {
			m := c.sess.meter
			w.draft, w.overCap = text, true
			w.problem = fmt.Sprintf("Your monthly spending cap (%s) is reached: about %s used this month. "+
				"Your message wasn't sent. Send it again to go on anyway; you won't be asked again until Featherlight is restarted.",
				cost.FormatUSD(m.cap), cost.FormatUSD(m.month.USD))
			return nil, true
		}
		c.capOK = true
	}

	from := c.from
	c.history = append(c.history, api.UserText(text))
	p, raw := c.contextPlan()
	c.from = p.From
	if p.Trimmed {
		w.notes = append(w.notes, fmt.Sprintf("This chat is over the %s-token budget, so Claude no longer sees the oldest %d %s. They stay on this page and in the saved chat.",
			groupDigits(c.sess.budget), p.From, plural(p.From, "message", "messages")))
	}
	req := api.MessageRequest{
		Model: c.sess.model, MaxTokens: c.sess.maxTokens, System: c.system,
		Messages: append([]api.Message(nil), c.history[p.From:]...),
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.lastSeq, w.lastText = seq, text
	w.seq++
	w.cancel, w.done = cancel, make(chan struct{})
	go w.reply(ctx, req, c.sess.client, c.sess.cache, text, from, raw)
	return w.done, true
}

// reply gets Claude's reply and brings the conversation up to date. It runs
// on its own goroutine; w.mu is only held around changes, so pages can be
// shown meanwhile.
func (w *webChat) reply(ctx context.Context, req api.MessageRequest, client *api.Client, cache bool, text string, from, raw int) {
	onText := func(s string) {
		w.mu.Lock()
		w.partial.WriteString(s)
		w.waiting = ""
		w.mu.Unlock()
	}
	started := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.partial.Len() > 0
	}
	plain := req.Messages
	if cache {
		req.Messages = api.WithCacheBreakpoint(plain)
	}
	var resp *api.MessageResponse
	err := client.WithRetry(ctx, func() error {
		var err error
		resp, err = client.StreamMessage(ctx, req, onText)
		if err != nil && cache && !started() && ctx.Err() == nil && cacheRefused(err) {
			// As in the terminal: send it again without caching.
			cache, req.Messages = false, plain
			w.mu.Lock()
			w.c.cacheBroken = true
			w.mu.Unlock()
			resp, err = client.StreamMessage(ctx, req, onText)
		}
		return err
	}, func(r api.Retry) bool {
		if started() {
			return false // a second reply would be worded differently
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if resp != nil && hasTokens(resp.Usage) {
			// Not a reply, but the tokens were probably billed.
			w.c.addUsage(nonEmpty(resp.Model, req.Model), resp.Usage)
			w.c.replies--
		}
		resp = nil
		w.waiting = retryStatus(r)[0] + "."
		return true
	})

	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.c
	stopped := err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled)
	before := c.replies
	kept := c.settle(req.Model, from, raw, stopped, resp, err)
	switch {
	case stopped && kept:
		w.notes = append(w.notes, "Stopped. Claude will remember its reply up to here.")
	case stopped:
		w.draft = text
		w.notes = append(w.notes, "Stopped before Claude replied. Your message is back in the box.")
	case err != nil:
		w.draft = text
		// There are no slash commands on the page.
		w.problem = strings.Replace(api.Explain(err), "'/model' or ", "", 1)
		var ae *api.APIError
		if errors.As(err, &ae) && (ae.StatusCode == 404 || ae.Type == "not_found_error") {
			w.problem += "\nModel used: " + req.Model + "."
		}
		if w.partial.Len() > 0 {
			w.notes = append(w.notes, "Part of a reply had arrived. It isn't part of the chat.")
		}
		w.notes = append(w.notes, "Your message is back in the box: press Send to try again.")
	default:
		if n := resp.StopNote(); n != "" {
			w.notes = append(w.notes, n)
		}
		if !kept {
			w.draft = text
			w.notes = append(w.notes, "Claude sent an empty reply. Your message is back in the box.")
		}
	}
	if kept && c.sess.autosave {
		first := c.file == ""
		if note, ok := w.save(); ok && first {
			w.notes = append(w.notes, note)
		}
	}
	if c.replies > before && c.sess.showCost {
		w.notes = append(w.notes, "Tokens: "+strings.Trim(usageLine(c.lastUsage, c.lastCost, c.lastPriced), "()")+".")
	}
	if n := c.sess.meter.capWarning(); n != "" {
		w.notes = append(w.notes, n)
	}
	w.partial.Reset()
	w.waiting = ""
	w.cancel()
	w.cancel = nil
	close(w.done)
}

func (w *webChat) clearNotes() {
	w.draft, w.problem, w.notes, w.overCap = "", "", nil, false
}

// save writes the conversation to its file, or a new one. note says where a
// new file went. w.mu must be held.
func (w *webChat) save() (note string, ok bool) {
	c := w.c
	path, first := c.file, c.file == ""
	if first {
		path = c.freshPath()
	}
	if err := c.write(path); err != nil {
		w.problem = "The chat couldn't be saved: " + err.Error()
		return "", false
	}
	name := strings.TrimSuffix(filepath.Base(path), chats.Ext)
	if first {
		return fmt.Sprintf("Saved as %q in %s.", name, filepath.Dir(path)), true
	}
	return fmt.Sprintf("Saved as %q.", name), true
}

// Save implements web.Chat.
func (w *webChat) Save() (note string, ok bool) {
	w.StopReply()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		return "", false // another page sent a message just now
	}
	if len(w.c.history) == 0 || !w.c.dirty {
		return "", true
	}
	w.problem, w.notes = "", nil
	if note, ok = w.save(); ok {
		w.notes = []string{note}
	}
	return note, ok
}

// StopReply implements web.Chat.
func (w *webChat) StopReply() {
	w.mu.Lock()
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// New implements web.Chat.
func (w *webChat) New(seq int, note string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil && seq == w.seq {
		w.mu.Unlock()
		w.StopReply()
		w.mu.Lock()
	}
	if w.cancel != nil || seq != w.seq {
		return
	}
	w.c.reset()
	w.clearNotes()
	if note != "" {
		w.notes = []string{note}
	}
	w.seq++
}

// View implements web.Chat.
func (w *webChat) View() web.View {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.c
	v := web.View{
		Seq: w.seq, Pending: w.cancel != nil, Partial: w.partial.String(), Waiting: w.waiting,
		Draft: w.draft, Problem: w.problem, Notes: append([]string(nil), w.notes...), OverCap: w.overCap,
	}
	for _, m := range c.history {
		v.Messages = append(v.Messages, web.Message{FromUser: m.Role == api.RoleUser, Text: messageText(m)})
	}
	v.Unsaved = len(c.history) > 0 && (c.dirty || v.Pending)
	v.CanSave = len(c.history) > 0 && c.dirty && !v.Pending
	return v
}

// close stops a reply being written and reports whether a conversation is
// lost because it wasn't saved.
func (w *webChat) close() (unsaved bool) {
	w.StopReply()
	return w.View().Unsaved
}
