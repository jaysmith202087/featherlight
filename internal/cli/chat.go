package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/attach"
	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/lineedit"
	"github.com/jaysmith202087/featherlight/internal/term"
	"github.com/jaysmith202087/featherlight/internal/textin"
	"github.com/jaysmith202087/featherlight/internal/trim"
)

// chatPrompt is shown before each line the user types.
const chatPrompt = "You: "

// replyLabel starts each of Claude's replies.
const replyLabel = "Claude: "

// MaxChatLine caps one typed or piped message, like MaxAskInput for 'ask'.
const MaxChatLine = MaxAskInput

func chatUsage(e io.Writer, fs *flag.FlagSet) {
	fmt.Fprintln(e, "Usage:")
	fmt.Fprintln(e, "  featherlight [chat] [options]")
	fmt.Fprintln(e)
	fmt.Fprintln(e, "Starts a conversation with Claude in this window. Type a message and press")
	fmt.Fprintln(e, "Enter; Claude remembers everything said earlier in the conversation.")
	fmt.Fprintln(e, "Press Ctrl-C to stop a reply early; the chat goes on.")
	fmt.Fprintln(e, "If the connection drops or Claude is busy, Featherlight tries again a few times.")
	fmt.Fprintln(e, "Type /help for the commands: /save keeps the conversation, /load opens a")
	fmt.Fprintln(e, "saved one, /model switches model, /new starts over, /cost shows tokens and cost.")
	fmt.Fprintln(e, "In long chats only the newest messages are sent, up to a token budget, and")
	fmt.Fprintln(e, "prompt caching makes follow-ups cheaper: /context shows and changes this.")
	fmt.Fprintln(e, "/attach <file> sends a text file with your next message; /paste takes several lines.")
	fmt.Fprintln(e, "Type /quit or press Ctrl-D (Ctrl-Z then Enter on Windows) to leave.")
	fmt.Fprintln(e, "Nothing is saved unless you type /save, or turn on autosave with")
	fmt.Fprintln(e, "'featherlight setup --autosave on'.")
	fmt.Fprintln(e, "--continue carries on with your newest saved chat; --resume <chat> with any")
	fmt.Fprintln(e, "other ('featherlight chats' lists them). /export saves a Markdown copy.")
	fmt.Fprintln(e)
	fmt.Fprintln(e, "Options:")
	fs.PrintDefaults()
}

func runChat(env Env) int {
	var opt askOptions
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.StringVar(&opt.model, "model", "", "model for this chat only (a list number, a name like \"sonnet\", or a full ID)")
	fs.IntVar(&opt.maxTokens, "max-tokens", 0, "longest reply to ask for, in tokens (default: your setting, normally 1024)")
	fs.StringVar(&opt.system, "system", "", "instructions for Claude for the whole chat, for example \"Answer in Spanish\"")
	resume := fs.String("resume", "", "carry on with a saved chat: a number from 'featherlight chats', a name or a file")
	cont := fs.Bool("continue", false, "carry on with the newest saved chat")
	fs.Usage = func() { chatUsage(env.Stderr, fs) }
	if err := fs.Parse(env.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		if *resume != "" {
			fmt.Fprintf(env.Stderr, "featherlight: put quotes around a chat name with spaces, for example: featherlight chat --resume \"%s %s\"\n", *resume, fs.Arg(0))
			return ExitUsage
		}
		fmt.Fprintf(env.Stderr, "featherlight: chat doesn't take a question on the command line (got %q).\n", strings.Join(fs.Args(), " "))
		fmt.Fprintln(env.Stderr, `Start the chat and type it there, or use: featherlight ask "your question"`)
		return ExitUsage
	}
	if opt.maxTokens < 0 || opt.maxTokens > maxAskTokens {
		fmt.Fprintf(env.Stderr, "featherlight: --max-tokens must be between 1 and %d\n", maxAskTokens)
		return ExitUsage
	}
	if *cont && *resume != "" {
		fmt.Fprintln(env.Stderr, "featherlight: use --continue (the newest chat) or --resume <chat>, not both")
		return ExitUsage
	}
	if *cont {
		*resume = "1" // the newest saved chat
	}

	sess, code := openSession(env, opt.model, opt.maxTokens)
	if code != ExitOK {
		return code
	}
	defer sess.close()
	c := &chat{
		env:         env,
		sess:        sess,
		system:      strings.TrimSpace(opt.system),
		startSystem: strings.TrimSpace(opt.system),
		in:          newChatInput(env),
	}
	if *resume != "" {
		if code := c.resume(*resume, *cont, opt.model == "", opt.system); code != ExitOK {
			return code
		}
	}
	return c.run()
}

// resume opens the saved chat arg before the chat starts (--resume,
// --continue). switchModel is false when --model was given; system is the
// --system text, which, when given, replaces the chat's saved instructions.
func (c *chat) resume(arg string, newest, switchModel bool, system string) int {
	env := c.env
	dir := c.chatsDir()
	if newest {
		l, err := chats.List(dir)
		if err != nil {
			fmt.Fprintln(env.Stderr, "featherlight:", err)
			return ExitError
		}
		if len(l) == 0 {
			fmt.Fprintf(env.Stderr, "featherlight: there are no saved chats to continue yet (they go in %s).\n", dir)
			fmt.Fprintln(env.Stderr, "Type /save in a chat to keep it, or turn on 'featherlight setup --autosave on'.")
			return ExitError
		}
	}
	path, err := resolveChat(dir, c.home(), arg, nil)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Run 'featherlight chats' to see your saved chats.")
		return ExitError
	}
	ch, err := chats.Load(path)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", explainLoad(err, arg, "'featherlight chats'"))
		return ExitError
	}
	c.open(path, ch, switchModel)
	if s := strings.TrimSpace(system); s != "" && s != c.system {
		c.system = s
		c.dirty = true
		fmt.Fprintln(env.Stdout, "Using the --system instructions instead of the saved ones.")
	}
	fmt.Fprintln(env.Stdout)
	return ExitOK
}

// chat is one interactive conversation.
type chat struct {
	env     Env
	sess    session
	system  string
	in      *chatInput
	history []api.Message // alternating user / assistant turns
	// files go with the next message (/attach); see attach.go.
	files []attach.File
	// outgoing is a message a command wants sent (/paste, /retry); slash
	// hands it on.
	outgoing string
	// unsent is the last message that failed or was held back, for /retry.
	unsent string
	// notedEncoding is set once the user has been told that their input
	// wasn't UTF-8 and how it was read.
	notedEncoding bool

	// startSystem is the --system text, which /new goes back to (a loaded
	// chat brings its own instructions).
	startSystem string
	// file is where this conversation was last saved or loaded from ("" if
	// never); title and created are kept from that file.
	file    string
	title   string
	created time.Time
	// dirty is set when the conversation changed since it was last saved
	// or loaded.
	dirty bool
	// autoFile is set while file is a name autosave picked (not one the
	// user chose), so /save <name> can move the chat instead of copying it.
	autoFile bool
	// autosaveFailed is set after an autosave problem was reported, so it
	// isn't repeated after every reply.
	autosaveFailed bool
	// exported is the Markdown file /export last wrote, which it may
	// overwrite without asking.
	exported string
	// pending names an action waiting for confirmation (the same command
	// typed again); armed is the one confirmable by the current line.
	pending, armed string
	// listed is the last list of saved chats shown by /load, so
	// "/load 2" opens the second one.
	listed []chats.Entry
	// Tokens used since the program started, for /cost.
	usage, lastUsage api.Usage
	replies          int
	// Estimated cost since the program started (replies with a known
	// price) and of the last reply; unpriced counts replies from models
	// with no price.
	costUSD, lastCost float64
	lastPriced        bool
	unpriced          int
	// capOK is set once the user chose to go on past the spending cap.
	capOK bool

	// Context management (context.go). from is the first message sent
	// (older ones are kept but no longer sent); est estimates token counts
	// and learns from the API's real ones.
	from int
	est  trim.Estimator
	// budgetChanged is set once /context changed the budget for this chat.
	budgetChanged bool
	// cacheBroken is set when the API turned down prompt caching and it
	// was switched off for the rest of the session.
	cacheBroken bool
	// cacheSaved is the estimated money prompt caching saved (negative:
	// cost extra so far); cachePriced is set once a reply could be priced.
	cacheSaved  float64
	cachePriced bool
}

func (c *chat) run() int {
	out := c.env.Stdout
	if c.in.interactive {
		fmt.Fprintf(out, "Featherlight chat with %s. Type /help for help, /quit to leave.\n", c.sess.model)
		if m := c.sess.meter; m != nil {
			m.startMonth()
			if w := m.capWarning(); w != "" {
				fmt.Fprintln(c.env.Stderr, c.sess.errc.paint(sgrError, w))
			}
		}
		fmt.Fprintln(out)
	}
	for {
		line, err := c.in.read(c.prompt())
		switch {
		case errors.Is(err, lineedit.ErrInterrupted):
			if strings.TrimSpace(line) == "" {
				return c.bye()
			}
			continue // Ctrl-C with text typed: drop the line, ask again
		case errors.Is(err, io.EOF):
			return c.bye()
		case err != nil:
			fmt.Fprintln(c.env.Stderr, "featherlight:", err)
			return ExitError
		}
		text := line
		if c.in.dropped() == 0 { // else it may end in half a character
			var ok bool
			if text, ok = c.decode(line); !ok {
				continue
			}
		}
		text = strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
		if text == "" {
			continue
		}
		c.in.history.Add(line)
		if n := c.in.dropped(); n > 0 {
			if c.in.editor == nil {
				// Read from the Windows console, a script or a file.
				c.errorf("that line was too long (the limit is %d KB), so it wasn't sent. Put the text in a file and use /attach.", MaxChatLine>>10)
				continue
			}
			fmt.Fprintf(c.env.Stdout, "That was too long: the last %s characters were left out, so it wasn't sent.\n", groupDigits(n))
			fmt.Fprintln(c.env.Stdout, "Press Up and Enter to send the shorter version, or put the text in a file and use /attach.")
			fmt.Fprintln(c.env.Stdout)
			continue
		}
		c.armed, c.pending = c.pending, ""
		send, handled, quit := c.slash(text)
		if quit {
			return c.bye()
		}
		if handled {
			continue
		}
		if c.overCapHold(send) {
			continue
		}
		c.turn(send)
	}
}

// decode returns a typed or piped line as UTF-8. Lines that aren't UTF-8
// (a file saved as "ANSI" by an old Windows program, or a terminal set to an
// old character set) are read in the legacy code page, and the user is told
// once. Binary data is refused.
func (c *chat) decode(line string) (string, bool) {
	text, enc, err := textin.Decode([]byte(line))
	if err != nil {
		fmt.Fprintln(c.env.Stderr, c.sess.errc.paint(sgrError, "featherlight: that message wasn't sent: "+err.Error()))
		return "", false
	}
	if enc != textin.UTF8 && !c.notedEncoding {
		c.notedEncoding = true
		fmt.Fprintf(c.env.Stderr, "(Your text isn't UTF-8; it was read as %s.)\n", enc)
	}
	return text, true
}

func (c *chat) bye() int {
	if c.in.interactive {
		fmt.Fprintln(c.env.Stdout, "Bye!")
	}
	return ExitOK
}

// turn sends text with the conversation so far and prints the reply as it
// streams in. Ctrl-C stops the reply and returns to the prompt: the part
// already shown is kept in the conversation (so Claude knows what it said),
// or, if nothing had arrived yet, the message is dropped.
//
// A request that fails before any of the reply has arrived is tried again a
// few times when that may help (a busy API, a dropped connection); Ctrl-C
// stops the waiting too.
//
// A reply that fails for good is not kept, and neither is the message that asked for
// it, so the conversation stays valid; the message can be sent again from
// the history (Up arrow).
func (c *chat) turn(text string) {
	env := c.env
	from := c.from
	c.history = append(c.history, attach.Message(c.files, text))
	c.unsent = text // until a reply arrives
	msgs, raw := c.prepare()
	req := api.MessageRequest{
		Model:     c.sess.model,
		MaxTokens: c.sess.maxTokens,
		Messages:  msgs,
		System:    c.system,
	}
	if c.sess.cache {
		// Cache everything up to the new message: the next message then
		// reads it back from the cache instead of paying full price.
		req.Messages = api.WithCacheBreakpoint(msgs)
	}
	base := env.Ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	defer cancel()

	// While the reply streams, Ctrl-C cancels it instead of ending the
	// program. (At the prompt Ctrl-C keeps its usual meaning.)
	sigs := make(chan os.Signal, 1)
	stopSigs := env.interrupts(sigs)
	done := make(chan struct{})
	go func() {
		select {
		case <-sigs:
			cancel()
		case <-done:
		}
	}()

	io.WriteString(env.Stdout, c.sess.out.paint(sgrClaude, strings.TrimSpace(replyLabel))+" ")
	isTerm, width := replyTerminal(env)
	out := newReplyWriter(env.Stdout, isTerm, width, lineedit.StringWidth(replyLabel))
	out.canShow = c.sess.out.canShow
	cacheNote := false
	send := func() (*api.MessageResponse, error) {
		resp, err := c.sess.client.StreamMessage(ctx, req, out.WriteString)
		if err != nil && c.sess.cache && !out.wrote() && ctx.Err() == nil && cacheRefused(err) {
			// Turned down before anything was shown: send it again without
			// caching, and leave caching off for the rest of the session.
			c.sess.cache, c.cacheBroken, cacheNote = false, true, true
			req.Messages = msgs
			resp, err = c.sess.client.StreamMessage(ctx, req, out.WriteString)
		}
		return resp, err
	}
	resp, err := sendWithRetry(ctx, c.sess.client, env.Stderr, out, send, func(lost *api.MessageResponse) {
		// Not a reply, but the tokens were probably billed.
		c.addUsage(nonEmpty(lost.Model, req.Model), lost.Usage)
		c.replies--
	})
	close(done)
	stopSigs()
	wrote := out.wrote()
	out.finish()
	if !wrote {
		io.WriteString(env.Stdout, "\n") // end the label's line
	}

	if cacheNote {
		fmt.Fprintln(env.Stderr, "(The API turned down prompt caching, so it's off for the rest of this chat.)")
	}
	stopped := err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled)
	kept := c.settle(req.Model, from, raw, stopped, resp, err)
	if stopped {
		c.stopped(text, kept)
		return
	}
	if err != nil {
		if wrote {
			fmt.Fprintln(env.Stderr, "(The reply above is incomplete and won't be part of the conversation.)")
		}
		fmt.Fprintln(env.Stderr, c.sess.errc.paint(sgrError, "featherlight: "+api.Explain(err)))
		var ae *api.APIError
		if errors.As(err, &ae) && (ae.StatusCode == 404 || ae.Type == "not_found_error") {
			fmt.Fprintf(env.Stderr, "Model used: %s. Leave the chat and run 'featherlight models --refresh' to see the current list.\n", req.Model)
		}
		if c.in.interactive {
			fmt.Fprintln(env.Stderr, "Your message wasn't kept. "+c.howToResend(text))
		}
		fmt.Fprintln(env.Stdout)
		return
	}
	if note := resp.StopNote(); note != "" {
		fmt.Fprintln(env.Stderr, note)
	}
	if kept {
		c.autosave()
	} else {
		fmt.Fprintln(env.Stderr, "(Claude sent an empty reply, so this exchange won't be part of the conversation.)")
	}
	c.costNotes()
	fmt.Fprintln(env.Stdout)
}

// settle brings the conversation and the counters up to date once the newest
// message has got its reply, failed (err) or was stopped by the user. resp is
// what arrived, possibly part of a reply or nil; from is where sending
// started before the message (see dropMessage) and raw its uncorrected size
// estimate. A stopped reply is kept as far as it got; a failed one isn't. It
// reports whether the exchange is now part of the conversation. The web page
// (webchat.go) uses it too.
func (c *chat) settle(reqModel string, from, raw int, stopped bool, resp *api.MessageResponse, err error) (kept bool) {
	reply := ""
	if resp != nil {
		if err == nil || stopped {
			reply = resp.Text()
		}
		if err == nil || hasTokens(resp.Usage) {
			model := nonEmpty(resp.Model, reqModel)
			c.addUsage(model, resp.Usage)
			c.addCacheSavings(model, resp.Usage)
		}
		if err == nil {
			c.est.Calibrate(raw, cost.PromptTokens(resp.Usage))
		}
	}
	if stopped {
		// The API refuses an assistant turn that ends in white space.
		reply = strings.TrimRightFunc(reply, unicode.IsSpace)
	}
	if strings.TrimSpace(reply) == "" {
		// The API refuses an empty assistant turn, so drop the pair.
		c.dropMessage(from)
		return false
	}
	c.history = append(c.history, api.AssistantText(reply))
	c.sent()
	return true
}

// dropMessage takes the newest message back out of the conversation after it
// got no usable reply. from is where sending started before it was added:
// if the message was so big that older ones were trimmed to make room, they
// are sent again next time.
func (c *chat) dropMessage(from int) {
	c.history = c.history[:len(c.history)-1]
	c.from = from
}

// sent notes that the newest message is now part of the conversation: its
// attached files went with it.
func (c *chat) sent() {
	c.dirty = true
	c.files, c.unsent = nil, ""
}

// stopped tells the user what became of the message text after Ctrl-C; kept
// is whether part of a reply had arrived and stays in the conversation.
func (c *chat) stopped(text string, kept bool) {
	env := c.env
	if kept {
		fmt.Fprintln(env.Stderr, "(Stopped. Claude will remember its reply up to here.)")
		c.autosave()
	} else {
		if c.in.interactive {
			fmt.Fprintln(env.Stderr, "(Stopped before Claude replied. "+c.howToGetBack(text)+")")
		} else {
			fmt.Fprintln(env.Stderr, "(Stopped before Claude replied.)")
		}
	}
	c.costNotes()
	fmt.Fprintln(env.Stdout)
}

// chatInput reads the user's lines: with Featherlight's line editor on a
// terminal that supports raw mode (Linux, macOS), with the terminal's own
// line input otherwise (the Windows console has arrow-key editing and
// history built in), or line by line from a pipe or file (no prompts).
type chatInput struct {
	in          *bufio.Reader
	out         io.Writer
	file        *os.File // the terminal, when input is one
	editor      *lineedit.Editor
	history     *lineedit.History
	interactive bool
	cut         int // bytes left out of the last line (without the editor)
}

func newChatInput(env Env) *chatInput {
	ci := &chatInput{out: env.Stdout, history: &lineedit.History{}}
	f, isFile := env.Stdin.(*os.File)
	if isFile && term.IsTerminal(f) || env.forceEditor {
		ci.in = bufio.NewReader(env.Stdin)
	} else {
		// Piped or redirected input may be a UTF-16 file (PowerShell 5).
		ci.in = bufio.NewReader(textin.NewReader(env.Stdin))
	}
	switch {
	case env.forceEditor:
		// Tests: drive the editor with scripted keys, no real terminal.
		ci.interactive = true
		ci.editor = &lineedit.Editor{In: ci.in, Out: env.Stdout, History: ci.history}
	case isFile && term.IsTerminal(f):
		ci.interactive = true
		ci.file = f
		if restore, err := term.MakeRaw(f); err == nil {
			restore()
			width := func() int { return term.Width(f) }
			if of, ok := env.Stdout.(*os.File); ok {
				width = func() int {
					if w := term.Width(of); w > 0 {
						return w
					}
					return term.Width(f)
				}
			}
			ci.editor = &lineedit.Editor{
				In: ci.in, Out: env.Stdout, History: ci.history, Width: width,
				BracketedPaste: env.Getenv("TERM") != "dumb",
			}
		}
	}
	return ci
}

// read shows prompt (when interactive) and returns one line.
func (ci *chatInput) read(prompt string) (string, error) {
	if ci.editor != nil {
		if ci.file != nil {
			restore, err := term.MakeRaw(ci.file)
			if err != nil {
				ci.editor = nil // fall back to plain line input from now on
				return ci.read(prompt)
			}
			defer restore()
		}
		return ci.editor.ReadLine(prompt)
	}
	if ci.interactive {
		fmt.Fprint(ci.out, prompt)
	}
	s, cut, err := readLimitedLine(ci.in, MaxChatLine)
	ci.cut = cut
	if err != nil && !(errors.Is(err, io.EOF) && s != "") {
		if ci.interactive && errors.Is(err, io.EOF) {
			fmt.Fprintln(ci.out)
		}
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// dropped is how much of the last line was left out because it was too long:
// characters with the line editor, bytes without.
func (ci *chatInput) dropped() int {
	if ci.editor == nil {
		return ci.cut
	}
	return ci.editor.Dropped
}

// readLimitedLine reads one line, keeping at most limit bytes of it. The
// rest of a longer line is read and dropped; cut is how many bytes that was.
func readLimitedLine(r *bufio.Reader, limit int) (line string, cut int, err error) {
	var b []byte
	for {
		chunk, err := r.ReadSlice('\n')
		room := limit - len(b)
		if len(chunk) < room {
			room = len(chunk)
		}
		b = append(b, chunk[:room]...)
		cut += len(chunk) - room
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if cut > 0 && len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			cut-- // a line of exactly limit bytes only lost its line end
		}
		return string(b), cut, err
	}
}
