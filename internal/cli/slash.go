package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/attach"
	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/term"
)

// slashCommand is one chat command, such as /save.
type slashCommand struct {
	name    string
	aliases []string
	args    string // shown in /help, e.g. "[name]"
	summary string
	run     func(c *chat, arg string) (quit bool)
}

// slashCommands returns the chat commands in the order /help lists them.
func slashCommands() []slashCommand {
	return []slashCommand{
		{"help", []string{"h", "?"}, "", "show this help", (*chat).cmdHelp},
		{"attach", nil, "[file]", "send a text file with your next message (alone: list them)", (*chat).cmdAttach},
		{"detach", []string{"unattach"}, "[name]", "remove an attached file (alone: all of them)", (*chat).cmdDetach},
		{"paste", nil, "[text]", "paste or type several lines as one message", (*chat).cmdPaste},
		{"retry", []string{"resend"}, "", "send the last message again if it failed", (*chat).cmdRetry},
		{"new", []string{"reset"}, "", "start a new conversation", (*chat).cmdNew},
		{"model", []string{"models"}, "[name]", "show the models, or switch model for this chat", (*chat).cmdModel},
		{"save", nil, "[name]", "save this conversation (again: update it)", (*chat).cmdSave},
		{"load", []string{"open", "resume"}, "[name]", "list saved conversations, or open one", (*chat).cmdLoad},
		{"export", []string{"md"}, "[name]", "save this conversation as a Markdown (.md) file", (*chat).cmdExport},
		{"clear", []string{"cls"}, "", "clear the screen (the conversation goes on)", (*chat).cmdClear},
		{"cost", []string{"usage", "tokens"}, "", "show the tokens used and estimated cost", (*chat).cmdCost},
		{"context", []string{"ctx", "budget"}, "[size]", "show how much of the chat is sent, or change the limit", (*chat).cmdContext},
		{"quit", []string{"exit", "bye", "q"}, "", "leave (or press Ctrl-D; Ctrl-Z then Enter on Windows)", (*chat).cmdQuit},
	}
}

// findSlash returns the command called name (or one of its aliases).
func findSlash(name string) (slashCommand, bool) {
	name = strings.ToLower(name)
	for _, sc := range slashCommands() {
		if sc.name == name {
			return sc, true
		}
		for _, a := range sc.aliases {
			if a == name {
				return sc, true
			}
		}
	}
	return slashCommand{}, false
}

// Results of parseSlash.
const (
	slashMessage = iota // send the (possibly changed) text to Claude
	slashKnown          // run a command
	slashUnknown        // looks like a command, but there is none by that name
)

// parseSlash decides what a line starting with "/" is. "/save trip" is a
// command with an argument; "/etc/hosts is missing" or "/ 2" is a message.
// A line starting with "//" is a message with the first "/" removed, so
// anything can be sent. Text of several lines (a paste) is always a message.
// It returns the kind, the command name and its
// argument, or for a message the text to send.
func parseSlash(text string) (kind int, name, arg string) {
	if strings.HasPrefix(text, "//") {
		return slashMessage, "", text[1:]
	}
	if !strings.HasPrefix(text, "/") || strings.Contains(text, "\n") {
		return slashMessage, "", text
	}
	word, rest := text[1:], ""
	if i := strings.IndexAny(word, " \t"); i >= 0 {
		word, rest = word[:i], strings.TrimSpace(word[i+1:])
	}
	if word == "" {
		return slashMessage, "", text
	}
	if sc, ok := findSlash(word); ok {
		return slashKnown, sc.name, rest
	}
	if rest != "" {
		return slashMessage, "", text
	}
	for _, r := range strings.ToLower(word) {
		if (r < 'a' || r > 'z') && r != '?' && r != '-' {
			return slashMessage, "", text
		}
	}
	return slashUnknown, strings.ToLower(word), ""
}

// suggestSlash returns the command closest to a mistyped name, or "".
func suggestSlash(name string) string {
	best, bestDist := "", 3
	for _, sc := range slashCommands() {
		for _, n := range append([]string{sc.name}, sc.aliases...) {
			if len(n) < 2 {
				continue
			}
			if d := editDistance(name, n); d < bestDist {
				best, bestDist = sc.name, d
			}
		}
	}
	return best
}

// slash runs the line text if it is a command and reports whether it was
// handled (handled is false for a message, which is returned as send) and
// whether the chat should end.
func (c *chat) slash(text string) (send string, handled, quit bool) {
	kind, name, arg := parseSlash(text)
	switch kind {
	case slashMessage:
		return arg, false, false
	case slashUnknown:
		out := c.env.Stdout
		if s := suggestSlash(name); s != "" {
			fmt.Fprintf(out, "Unknown command /%s. Did you mean /%s? Type /help to see the commands.\n", name, s)
		} else {
			fmt.Fprintf(out, "Unknown command /%s. Type /help to see the commands.\n", name)
		}
		fmt.Fprintln(out, "(To send a message that starts with /, type // at the start.)")
		fmt.Fprintln(out)
		return "", true, false
	}
	sc, _ := findSlash(name)
	quit = sc.run(c, arg)
	if c.outgoing != "" {
		send, c.outgoing = c.outgoing, ""
		return send, false, false
	}
	if !quit {
		fmt.Fprintln(c.env.Stdout)
	}
	return "", true, quit
}

// confirmed reports whether the user already typed the same command just
// before (key names it), which confirms an action that would lose
// something. Otherwise it arms the confirmation for next time. Chats read
// from a pipe or file never ask: there is nobody to answer.
func (c *chat) confirmed(key string) bool {
	if !c.in.interactive || c.armed == key {
		return true
	}
	c.pending = key
	return false
}

// unsavedWarning reports whether the conversation has changes that would be
// lost, and if so arms a confirmation and explains how to go ahead.
func (c *chat) unsavedWarning(key, again string) bool {
	if !c.dirty || len(c.history) == 0 || c.confirmed(key) {
		return false
	}
	what := "This conversation isn't saved."
	if c.file != "" {
		what = "This conversation has changes that aren't saved."
	}
	fmt.Fprintf(c.env.Stdout, "%s Type /save to keep it, or %s again to go ahead anyway.\n", what, again)
	return true
}

func (c *chat) cmdHelp(string) bool {
	out := c.env.Stdout
	fmt.Fprintln(out, "Type a message and press Enter to send it. Claude sees the whole conversation.")
	fmt.Fprintln(out, "Commands:")
	for _, sc := range slashCommands() {
		left := "/" + sc.name
		if sc.args != "" {
			left += " " + sc.args
		}
		fmt.Fprintf(out, "  %-16s %s\n", left, sc.summary)
	}
	fmt.Fprintln(out, "Start a message with // to send text that begins with /.")
	if c.in.editor != nil {
		fmt.Fprintln(out, "Editing keys:")
		fmt.Fprintln(out, "  Left/Right, Home/End    move (also Ctrl-B/F, Ctrl-A/E)")
		fmt.Fprintln(out, "  Ctrl-Left/Right         move by word (also Alt-B/F)")
		fmt.Fprintln(out, "  Backspace, Delete       delete a character")
		fmt.Fprintln(out, "  Ctrl-W, Ctrl-U, Ctrl-K  delete the word before / to the start / to the end")
		fmt.Fprintln(out, "  Up/Down                 earlier messages (also Ctrl-P/N)")
		fmt.Fprintln(out, "  Alt-Enter               start a new line without sending")
		fmt.Fprintln(out, "  Ctrl-L                  clear the screen")
		fmt.Fprintln(out, "  Ctrl-C                  clear the line; on an empty line, leave")
		fmt.Fprintln(out, "Several pasted lines stay one message; press Enter to send it. If your")
		fmt.Fprintln(out, "terminal sends each line by itself instead, type /paste first.")
	} else if c.in.interactive {
		fmt.Fprintln(out, "Use Left/Right to edit and Up/Down for earlier messages.")
		fmt.Fprintln(out, "Before pasting several lines, type /paste (or each line is sent by itself).")
	}
	if c.in.interactive {
		fmt.Fprintln(out, "While Claude is replying, press Ctrl-C to stop the reply (the chat goes on).")
	}
	return false
}

func (c *chat) cmdQuit(string) bool {
	if c.dirty && len(c.history) > 0 && c.in.interactive {
		if c.file != "" {
			fmt.Fprintln(c.env.Stdout, "(The latest messages weren't saved.)")
		} else {
			fmt.Fprintln(c.env.Stdout, "(This conversation wasn't saved.)")
		}
	}
	return true
}

func (c *chat) cmdNew(arg string) bool {
	if arg != "" {
		fmt.Fprintln(c.env.Stdout, "/new doesn't take anything after it. (Use /save <name> to name a chat.)")
		return false
	}
	if c.unsavedWarning("new", "/new") {
		return false
	}
	c.reset()
	fmt.Fprintln(c.env.Stdout, "New conversation. Claude won't see the earlier messages.")
	c.stillAttached()
	return false
}

// reset starts a new, empty conversation (keeping the model and the
// --system instructions given at the start).
func (c *chat) reset() {
	c.history = nil
	c.from = 0
	c.system = c.startSystem
	c.file, c.title = "", ""
	c.created = time.Time{}
	c.dirty, c.autoFile = false, false
	c.exported = ""
}

func (c *chat) cmdClear(arg string) bool {
	if arg != "" {
		fmt.Fprintln(c.env.Stdout, "/clear doesn't take anything after it. (To start over, type /new.)")
		return false
	}
	if c.env.clearScreen != nil {
		c.env.clearScreen()
		return false
	}
	f, ok := c.env.Stdout.(*os.File)
	if !ok || term.Clear(f) != nil {
		if c.in.interactive {
			fmt.Fprintln(c.env.Stdout, "This window can't be cleared.")
		}
	}
	return false
}

func (c *chat) cmdModel(arg string) bool {
	env, out := c.env, c.env.Stdout
	if arg == "" {
		cat := loadCatalog(env, c.sess.store, false)
		printCatalog(out, cat, c.sess.model)
		fmt.Fprintln(out, "Type /model <number or name> to switch for this chat, for example /model sonnet.")
		return false
	}
	id, name, ok := c.matchModel(arg)
	if !ok {
		return false
	}
	if id == c.sess.model {
		fmt.Fprintf(out, "Already using %s.\n", modelLabel(id, name))
		return false
	}
	c.sess.model = id
	if len(c.history) > 0 {
		c.dirty = true // the saved chat records its model
	}
	fmt.Fprintf(out, "Now using %s for this chat. Claude still sees the whole conversation.\n", modelLabel(id, name))
	fmt.Fprintf(out, "To make it your default, leave the chat and run: featherlight models use %s\n", id)
	return false
}

// matchModel finds the model the user asked for with /model, explaining
// on stderr when there is no single match.
func (c *chat) matchModel(query string) (id, name string, ok bool) {
	q := strings.TrimSpace(query)
	if looksLikeModelID(q) {
		cat := loadCatalog(c.env, c.sess.store, false)
		if m, found := cat.Find(q); found {
			return m.ID, m.Name(), true
		}
		return q, "", true // the API will say if it doesn't exist
	}
	cat := loadCatalog(c.env, c.sess.store, false)
	m, err := cat.Match(q)
	if err != nil {
		c.errorf("%v. Type /model to see the list.", err)
		return "", "", false
	}
	return m.ID, m.Name(), true
}

func modelLabel(id, name string) string {
	if name == "" || name == id {
		return id
	}
	return name + " (" + id + ")"
}

func (c *chat) cmdCost(string) bool {
	out := c.env.Stdout
	m := c.sess.meter
	if c.replies == 0 {
		fmt.Fprintln(out, "No tokens used yet: nothing has been sent to Claude.")
		c.monthLine()
		return false
	}
	u := c.usage
	fmt.Fprintf(out, "Since you started Featherlight (%d %s):\n", c.replies, plural(c.replies, "reply", "replies"))
	fmt.Fprintf(out, "  sent to Claude:    %s tokens  (each message resends the conversation so far)\n", groupDigits(cost.PromptTokens(u)))
	if u.CacheReadInputTokens > 0 || u.CacheCreationInputTokens > 0 {
		fmt.Fprintf(out, "    of which cached: %s read, %s written\n", groupDigits(u.CacheReadInputTokens), groupDigits(u.CacheCreationInputTokens))
	}
	fmt.Fprintf(out, "  written by Claude: %s tokens\n", groupDigits(u.OutputTokens))
	if c.replies > c.unpriced {
		fmt.Fprintf(out, "  estimated cost:    %s", cost.FormatUSD(c.costUSD))
		if c.unpriced > 0 {
			fmt.Fprintf(out, " (plus %d %s from a model with no price)", c.unpriced, plural(c.unpriced, "reply", "replies"))
		}
		fmt.Fprintln(out)
	} else {
		fmt.Fprintf(out, "  estimated cost:    unknown: %s has no price in the list ('featherlight cost --edit-prices' to add it)\n", c.sess.model)
	}
	l := c.lastUsage
	fmt.Fprintf(out, "Last reply: %s sent, %s written", groupDigits(cost.PromptTokens(l)), groupDigits(l.OutputTokens))
	if c.lastPriced {
		fmt.Fprintf(out, ", about %s", cost.FormatUSD(c.lastCost))
	}
	fmt.Fprintln(out, ".")
	if m != nil {
		if p, ok := m.prices.Lookup(c.sess.model); ok {
			fmt.Fprintf(out, "Prices for %s: %s per million tokens sent, %s per million written.\n",
				c.sess.model, cost.FormatRate(p.Input), cost.FormatRate(p.Output))
		}
	}
	c.monthLine()
	fmt.Fprintln(out, "Estimates only; your real bill is at https://console.anthropic.com (Usage).")
	return false
}

// monthLine shows this month's estimated total and the cap, if any.
func (c *chat) monthLine() {
	m := c.sess.meter
	if m == nil {
		return
	}
	m.startMonth()
	out := c.env.Stdout
	fmt.Fprintf(out, "This month on this computer: about %s", cost.FormatUSD(m.month.USD))
	if m.cap > 0 {
		fmt.Fprintf(out, " of your %s cap", cost.FormatUSD(m.cap))
	}
	fmt.Fprintln(out, ". ('featherlight cost' shows more.)")
}

// addUsage counts the tokens of one reply (also a stopped one) and its
// estimated cost, and adds the cost to this month's total.
func (c *chat) addUsage(model string, u api.Usage) {
	c.replies++
	c.lastUsage = u
	c.usage.InputTokens += u.InputTokens
	c.usage.OutputTokens += u.OutputTokens
	c.usage.CacheCreationInputTokens += u.CacheCreationInputTokens
	c.usage.CacheReadInputTokens += u.CacheReadInputTokens
	c.lastCost, c.lastPriced = 0, false
	if c.sess.meter == nil {
		return
	}
	usd, ok, problem := c.sess.meter.record(model, u)
	if problem != "" {
		c.errorf("%s", problem)
	}
	c.lastCost, c.lastPriced = usd, ok
	if ok {
		c.costUSD += usd
	} else {
		c.unpriced++
	}
}

// costNotes prints, after a reply, the short tokens-and-cost line (in an
// interactive chat, unless turned off) and any spending-cap warning.
func (c *chat) costNotes() {
	if c.replies == 0 {
		return
	}
	errw := c.env.Stderr
	if c.in.interactive && c.sess.showCost {
		fmt.Fprintln(errw, c.sess.errc.paint(sgrNote, usageLine(c.lastUsage, c.lastCost, c.lastPriced)))
	}
	if m := c.sess.meter; m != nil {
		if w := m.capWarning(); w != "" {
			fmt.Fprintln(errw, c.sess.errc.paint(sgrError, w))
		}
	}
}

// overCapHold stops a message once this month's estimated spending has
// reached the cap, until the user sends it again (Up, then Enter) to go
// on; after that the chat doesn't ask again. Piped chats never wait.
func (c *chat) overCapHold(text string) bool {
	m := c.sess.meter
	if c.capOK || m == nil || !m.overCap() || !c.in.interactive {
		return false
	}
	if c.confirmed("cap " + text) {
		c.capOK = true
		return false
	}
	c.unsent = text
	fmt.Fprintf(c.env.Stdout, "Your monthly spending cap (%s) is reached: about %s used this month.\n", cost.FormatUSD(m.cap), cost.FormatUSD(m.month.USD))
	fmt.Fprintln(c.env.Stdout, "Press Up and Enter to send the message anyway (the chat won't ask again),")
	if c.in.editor == nil && strings.Contains(text, "\n") {
		fmt.Fprintln(c.env.Stdout, "or /retry for a message of several lines,")
	}
	fmt.Fprintln(c.env.Stdout, "or type /quit. 'featherlight cost --cap' changes the cap.")
	fmt.Fprintln(c.env.Stdout)
	return true
}

// groupDigits writes n with thousands separators: 1234567 -> "1,234,567".
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

// chatsDir is where /save and /load keep chats by default.
func (c *chat) chatsDir() string { return c.sess.store.ChatsDir() }

// home is the user's home folder, for "~" in paths ("" if unknown).
func (c *chat) home() string { return homeDir(c.env) }

// pathFor turns what the user typed after /save or /load into a file path:
// a path when it looks like one, otherwise a name in the chats folder.
func (c *chat) pathFor(arg string) (string, error) {
	if chats.IsPath(arg) {
		return chats.ExpandPath(arg, c.home())
	}
	n, err := chats.FileName(arg)
	if err != nil {
		return "", err
	}
	return filepath.Join(c.chatsDir(), n), nil
}

func (c *chat) cmdSave(arg string) bool {
	out := c.env.Stdout
	if len(c.history) == 0 {
		fmt.Fprintln(out, "Nothing to save yet: send a message first.")
		return false
	}
	var path string
	switch {
	case arg != "":
		p, err := c.pathFor(arg)
		if err != nil {
			c.errorf("%v", err)
			return false
		}
		if p != c.file && fileExists(p) && !sameFile(p, c.file) && !c.confirmed("save "+p) {
			fmt.Fprintf(out, "There is already a saved chat at %s.\n", p)
			fmt.Fprintf(out, "Type /save %s again to replace it, or choose another name.\n", arg)
			return false
		}
		path = p
	case c.file != "":
		path = c.file
	default:
		path = c.freshPath()
	}
	old, wasAuto := c.file, c.autoFile
	first := c.file == "" || c.autoFile
	if err := c.write(path); err != nil {
		c.errorf("couldn't save the conversation: %v", err)
		return false
	}
	c.autoFile = false
	if wasAuto && old != "" && old != path && !sameFile(old, path) {
		// Saved under a name: the file autosave picked isn't needed any more.
		// (sameFile: on Windows and macOS "Trip" and "trip" are one file.)
		os.Remove(old)
	}
	fmt.Fprintf(out, "Saved %d messages to %s\n", len(c.history), path)
	if first && !c.sess.autosave {
		fmt.Fprintln(out, "Type /save again later to update it. /load lists your saved chats.")
	} else if first {
		fmt.Fprintln(out, "Autosave will keep it up to date. /load lists your saved chats.")
	}
	return false
}

// chatFile returns the conversation as a chat file's contents.
func (c *chat) chatFile() *chats.Chat {
	now := c.env.now()
	created := c.created
	if created.IsZero() {
		created = now
	}
	title := c.title
	if title == "" && len(c.history) > 0 {
		title = chats.Title(c.firstWords(), 60)
	}
	return &chats.Chat{
		Title: title, Model: c.sess.model, System: c.system,
		Created: created.UTC(), Updated: now.UTC(),
		Messages: c.history,
	}
}

// write saves the conversation at path and remembers it as this chat's
// file.
func (c *chat) write(path string) error {
	ch := c.chatFile()
	if err := chats.Save(path, ch); err != nil {
		return err
	}
	c.file, c.title, c.created, c.dirty = path, ch.Title, ch.Created, false
	return nil
}

// autosave saves the conversation after a reply when the "autosave"
// setting is on: to its file, or the first time to a new file named from
// the date and first words. A problem is reported once, not after every
// reply.
func (c *chat) autosave() {
	if !c.sess.autosave || len(c.history) == 0 || !c.dirty {
		return
	}
	path, first := c.file, false
	if path == "" {
		path, first = c.freshPath(), true
	}
	if err := c.write(path); err != nil {
		if !c.autosaveFailed {
			c.autosaveFailed = true
			c.errorf("autosave failed: %v. Type /save to try again.", err)
		}
		return
	}
	c.autosaveFailed = false
	if first {
		c.autoFile = true
		if c.in.interactive {
			fmt.Fprintf(c.env.Stderr, "(Autosave: this chat is saved in %s. Type /save <name> to name it.)\n", path)
		}
	}
}

// freshPath picks a file name for a chat saved without a name: the date,
// time and first words, with " 2", " 3"... added if that name is taken.
func (c *chat) freshPath() string {
	name := chats.AutoName(c.env.now(), c.firstWords())
	base := strings.TrimSuffix(name, chats.Ext)
	p := filepath.Join(c.chatsDir(), name)
	for i := 2; fileExists(p) && i < 1000; i++ {
		p = filepath.Join(c.chatsDir(), fmt.Sprintf("%s %d%s", base, i, chats.Ext))
	}
	return p
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// maxListed is how many saved chats /load lists.
const maxListed = 20

func (c *chat) cmdLoad(arg string) bool {
	if arg == "" {
		return c.listChats()
	}
	path, err := c.loadPath(arg)
	if err != nil {
		c.errorf("%v", err)
		return false
	}
	if c.unsavedWarning("load "+path, "/load "+arg) {
		return false
	}
	ch, err := chats.Load(path)
	if err != nil {
		c.errorf("%s", explainLoad(err, arg, "/load"))
		return false
	}
	c.open(path, ch, true)
	return false
}

// open makes the chat saved at path the current conversation and says so,
// showing the last exchange. switchModel is false when --model was given on
// the command line, which wins over the model the chat was saved with.
func (c *chat) open(path string, ch *chats.Chat, switchModel bool) {
	out := c.env.Stdout
	c.history = ch.Messages
	c.from = 0
	c.system = ch.System
	c.file, c.title, c.created, c.dirty = path, ch.Title, ch.Created, false
	c.autoFile = false
	c.exported = "" // that was the other conversation's
	if len(c.history) == 0 {
		c.created = time.Time{}
	}
	when := ""
	if !ch.Updated.IsZero() {
		when = ", saved " + ch.Updated.Local().Format("2006-01-02 15:04")
	}
	fmt.Fprintf(out, "Opened %s (%d messages%s).\n", strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), len(ch.Messages), when)
	if switchModel && ch.Model != "" && ch.Model != c.sess.model {
		c.sess.model = ch.Model
		fmt.Fprintf(out, "Using %s, the model this chat was saved with. Type /model to change it.\n", ch.Model)
	}
	if ch.System != "" {
		fmt.Fprintf(out, "Instructions for Claude in this chat: %s\n", chats.Title(ch.System, 70))
	}
	if n := len(c.history); n >= 2 {
		fmt.Fprintln(out, "The last exchange:")
		files, text := attach.Split(c.history[n-2])
		for _, f := range files {
			fmt.Fprintf(out, "[attached: %s]\n", c.printable(describeFile(f)))
		}
		c.show(chatPrompt, sgrYou, text)
		c.show(replyLabel, sgrClaude, messageText(c.history[n-1]))
	}
	c.stillAttached()
}

// loadPath finds the file /load should open: a number from the last list,
// a path, or a name in the chats folder.
func (c *chat) loadPath(arg string) (string, error) {
	p, err := resolveChat(c.chatsDir(), c.home(), arg, c.listed)
	if err != nil && strings.Contains(err.Error(), "the list has") {
		return "", fmt.Errorf("%v. Type /load to see the list", err)
	}
	return p, err
}

// listChats prints the saved chats, newest first, numbered for /load.
func (c *chat) listChats() bool {
	out := c.env.Stdout
	dir := c.chatsDir()
	l, err := chats.List(dir)
	if err != nil {
		c.errorf("%v", err)
		return false
	}
	c.listed = l
	if len(l) == 0 {
		fmt.Fprintf(out, "No saved chats yet (they go in %s).\n", dir)
		fmt.Fprintln(out, "Type /save to save this conversation.")
		return false
	}
	fmt.Fprintf(out, "Saved chats, newest first (in %s):\n", dir)
	printChatList(out, l, false, c.file, c.printable)
	if len(l) > maxListed {
		fmt.Fprintf(out, "  ... and %d older ones (open them by name, or see 'featherlight chats --all').\n", len(l)-maxListed)
	}
	if c.file != "" {
		fmt.Fprintln(out, "* = this conversation")
	}
	fmt.Fprintln(out, "Type /load <number or name> to open one.")
	return false
}

func (c *chat) cmdExport(arg string) bool {
	out := c.env.Stdout
	if len(c.history) == 0 {
		fmt.Fprintln(out, "Nothing to export yet: send a message first.")
		return false
	}
	var path string
	arg = chats.Unquote(arg)
	switch {
	case arg != "":
		if chats.IsPath(arg) {
			p, err := chats.ExpandPathExt(arg, c.home(), chats.MarkdownExt)
			if err != nil {
				c.errorf("%v", err)
				return false
			}
			path = p
		} else {
			n, err := chats.FileName(strings.TrimSuffix(arg, chats.MarkdownExt))
			if err != nil {
				c.errorf("%v", err)
				return false
			}
			path = filepath.Join(c.chatsDir(), strings.TrimSuffix(n, chats.Ext)+chats.MarkdownExt)
		}
		if path != c.exported && fileExists(path) && !c.confirmed("export "+path) {
			fmt.Fprintf(out, "There is already a file at %s.\n", path)
			fmt.Fprintf(out, "Type /export %s again to replace it, or choose another name.\n", arg)
			return false
		}
	case c.file != "":
		path = markdownPathFor(c.file)
	default:
		name := chats.AutoName(c.env.now(), c.firstWords())
		path = filepath.Join(c.chatsDir(), strings.TrimSuffix(name, chats.Ext)+chats.MarkdownExt)
	}
	if err := writeMarkdown(path, c.chatFile()); err != nil {
		c.errorf("couldn't export the conversation: %v", err)
		return false
	}
	c.exported = path
	fmt.Fprintf(out, "Exported %d messages as Markdown to %s\n", len(c.history), path)
	if c.file == "" {
		fmt.Fprintln(out, "(That's a copy for reading. Type /save to keep the conversation so you can carry on later.)")
	}
	return false
}

// show prints a saved message with its label, wrapped and cleaned like a
// reply.
func (c *chat) show(label, sgr, text string) {
	env := c.env
	io.WriteString(env.Stdout, c.sess.out.paint(sgr, strings.TrimSpace(label))+" ")
	isTerm, width := replyTerminal(env)
	w := newReplyWriter(env.Stdout, isTerm, width, len(label))
	w.canShow = c.sess.out.canShow
	w.WriteString(text)
	w.finish()
}

// printable drops control characters from a file name before it is shown,
// and swaps characters the console can't draw.
func (c *chat) printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			b.WriteRune('?')
		case c.sess.out.canShow != nil && !c.sess.out.canShow(r):
			b.WriteRune('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// errorf prints a problem with a command on stderr, in red where colors
// are on.
func (c *chat) errorf(format string, a ...interface{}) {
	fmt.Fprintln(c.env.Stderr, c.sess.errc.paint(sgrError, "featherlight: "+fmt.Sprintf(format, a...)))
}
