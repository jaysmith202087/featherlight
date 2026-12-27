package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/models"
	"github.com/jaysmith202087/featherlight/internal/term"
	"github.com/jaysmith202087/featherlight/internal/textin"
)

// MaxAskInput caps how much piped text 'ask' reads, so a mistaken pipe (a
// whole disk image, say) can't fill a small laptop's memory or run up a big
// bill. About 250,000 words of English.
const MaxAskInput = 1 << 20

// ExitInterrupted is returned when the user stops a reply with Ctrl-C, the
// usual shell convention (128 + SIGINT).
const ExitInterrupted = 130

// maxAskTokens is the largest --max-tokens accepted. The API checks the
// real per-model limit; this only catches typos such as an extra zero.
const maxAskTokens = 128000

// askOptions are the settings for one 'ask' run.
type askOptions struct {
	model     string
	maxTokens int
	system    string
	noStream  bool
	usage     bool
	retries   int // times to try again after a failure that may pass
}

func askUsage(e io.Writer, fs *flag.FlagSet) {
	fmt.Fprintln(e, "Usage:")
	fmt.Fprintln(e, "  featherlight ask [options] <question>")
	fmt.Fprintln(e, "  featherlight ask [options] -               read the question from piped input")
	fmt.Fprintln(e, "  featherlight ask [options] <question> -    the question, then the piped text")
	fmt.Fprintln(e)
	fmt.Fprintln(e, "Asks Claude one question and prints the reply as it arrives. Nothing is saved.")
	fmt.Fprintln(e, "Press Ctrl-C to stop a reply early.")
	fmt.Fprintln(e)
	fmt.Fprintln(e, "Examples:")
	fmt.Fprintln(e, `  featherlight ask "What is a good way to back up an old laptop?"`)
	fmt.Fprintln(e, `  featherlight ask --model sonnet "Explain this error" - < error.txt`)
	fmt.Fprintln(e)
	fmt.Fprintln(e, "Options:")
	fs.PrintDefaults()
}

func runAsk(env Env) int {
	var opt askOptions
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.StringVar(&opt.model, "model", "", "model for this question only (a list number, a name like \"sonnet\", or a full ID)")
	fs.IntVar(&opt.maxTokens, "max-tokens", 0, "longest reply to ask for, in tokens (default: your setting, normally 1024)")
	fs.StringVar(&opt.system, "system", "", "instructions for Claude, for example \"Answer in Spanish\"")
	fs.BoolVar(&opt.noStream, "no-stream", false, "wait for the whole reply instead of showing it as it arrives")
	fs.BoolVar(&opt.usage, "usage", false, "print the tokens used and the estimated cost after the reply (on stderr)")
	fs.IntVar(&opt.retries, "retries", api.DefaultAttempts-1, "times to try again when the connection fails or Claude is busy (0: never)")
	fs.Usage = func() { askUsage(env.Stderr, fs) }

	words, err := parseInterspersed(fs, env.Args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if opt.maxTokens < 0 || opt.maxTokens > maxAskTokens {
		fmt.Fprintf(env.Stderr, "featherlight: --max-tokens must be between 1 and %d\n", maxAskTokens)
		return ExitUsage
	}

	if opt.retries < 0 || opt.retries > maxRetries {
		fmt.Fprintf(env.Stderr, "featherlight: --retries must be between 0 and %d\n", maxRetries)
		return ExitUsage
	}
	retriesSet := false
	fs.Visit(func(f *flag.Flag) { retriesSet = retriesSet || f.Name == "retries" })

	question, code := askQuestion(env, words)
	if code != ExitOK {
		return code
	}

	sess, code := openSession(env, opt.model, opt.maxTokens)
	if code != ExitOK {
		return code
	}
	req := api.MessageRequest{
		Model:     sess.model,
		MaxTokens: sess.maxTokens,
		Messages:  []api.Message{api.UserText(question)},
		System:    strings.TrimSpace(opt.system),
	}
	if retriesSet {
		sess.client.Retry.Attempts = opt.retries + 1
	}
	defer sess.close()
	if sess.meter != nil {
		sess.meter.startMonth()
		// Near or over the cap already: say so, but ask anyway (there is
		// nobody to confirm on a one-shot command).
		if w := sess.meter.capWarning(); w != "" {
			fmt.Fprintln(env.Stderr, w)
		}
	}
	return sendAsk(env, sess, req, opt)
}

// session is what a command needs to talk to Claude: a client with the
// user's key, the model and the longest reply to ask for.
type session struct {
	client    *api.Client
	store     *config.Store
	model     string
	maxTokens int
	out, errc console // how to print to stdout and stderr
	restore   func()  // undoes console changes; never nil after openSession
	autosave  bool    // the "autosave" setting
	meter     *meter  // prices replies and keeps the monthly total
	showCost  bool    // show tokens and cost after each chat reply
	budget    int     // chat context budget in tokens (0: send everything)
	budgetSet int     // the context_budget setting as saved (0: default)
	cache     bool    // use prompt caching in chats
}

// close puts the console back as it was.
func (s session) close() {
	if s.restore != nil {
		s.restore()
	}
}

// openSession reads the key and settings and picks the model (--model, else
// the saved choice, else the default) and reply length (--max-tokens, else
// the saved setting). Problems are explained on stderr; the int is ExitOK or
// the exit code to stop with.
func openSession(env Env, flagModel string, flagMaxTokens int) (session, int) {
	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return session{}, ExitError
	}
	key, warns, err := store.ResolveKey()
	warnAll(env.Stderr, warns)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return session{}, ExitError
	}
	if !key.IsSet() {
		fmt.Fprintln(env.Stderr, "featherlight: no API key is set yet. Run 'featherlight setup' to add yours.")
		return session{}, ExitError
	}
	cfg, cerr := store.Load()
	if cerr != nil {
		fmt.Fprintln(env.Stderr, "warning:", cerr)
	}
	model, code := askModel(env, store, cfg, flagModel)
	if code != ExitOK {
		return session{}, code
	}
	maxTokens := cfg.MaxTokens
	if flagMaxTokens > 0 {
		maxTokens = flagMaxTokens
	}
	if maxTokens <= 0 {
		maxTokens = config.DefaultMaxTokens
	}
	choice := chooseColor(env.Getenv, cfg.Color)
	out, undoOut := openConsole(env, env.Stdout, choice)
	errc, undoErr := openConsole(env, env.Stderr, choice)
	return session{
		client: env.newClient(key.Value()), store: store, model: model, maxTokens: maxTokens,
		out: out, errc: errc,
		restore:   func() { undoErr(); undoOut() },
		autosave:  cfg.Autosave,
		meter:     newMeter(env, store, cfg),
		showCost:  !cfg.HideCost,
		budget:    cfg.Budget(),
		budgetSet: cfg.ContextBudget,
		cache:     !cfg.NoPromptCache,
	}, ExitOK
}

// parseInterspersed parses flags that may come before or after the words of
// the question ("ask how are you --model opus"). Everything after a bare
// "--" is taken as words, so a question may itself start with "-".
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var tail []string
	for i, a := range args {
		if a == "--" {
			tail = append([]string{}, args[i+1:]...)
			args = args[:i]
			break
		}
	}
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		words = append(words, fs.Arg(0))
		args = fs.Args()[1:]
	}
	return append(words, tail...), nil
}

// askQuestion builds the question from the command-line words and, when a
// word is "-" (or there are no words and input is piped), from stdin.
func askQuestion(env Env, words []string) (string, int) {
	readStdin := false
	var parts []string
	for _, w := range words {
		if w == "-" {
			readStdin = true
			continue
		}
		parts = append(parts, w)
	}
	if len(parts) == 0 && !readStdin {
		if f, ok := env.Stdin.(*os.File); ok && term.IsTerminal(f) {
			fmt.Fprintln(env.Stderr, "featherlight: what would you like to ask? Put your question after 'ask', in quotes:")
			fmt.Fprintln(env.Stderr, `  featherlight ask "What is a good way to back up an old laptop?"`)
			return "", ExitUsage
		}
		readStdin = true // "echo question | featherlight ask"
	}
	question := strings.TrimSpace(strings.Join(parts, " "))
	if readStdin {
		piped, err := readAll(env.Stdin, MaxAskInput)
		if err != nil {
			fmt.Fprintln(env.Stderr, "featherlight:", err)
			return "", ExitError
		}
		text, enc, err := textin.Decode([]byte(piped))
		if err != nil {
			fmt.Fprintln(env.Stderr, "featherlight: the piped input can't be sent:", err)
			return "", ExitError
		}
		if enc != textin.UTF8 && strings.TrimSpace(text) != "" {
			fmt.Fprintf(env.Stderr, "(The piped text isn't UTF-8; it was read as %s.)\n", enc)
		}
		piped = strings.TrimSpace(text)
		switch {
		case piped == "":
		case question == "":
			question = piped
		default:
			question += "\n\n" + piped
		}
	}
	if question == "" {
		fmt.Fprintln(env.Stderr, "featherlight: the question is empty. Run 'featherlight ask --help' for examples.")
		return "", ExitUsage
	}
	return question, ExitOK
}

// readAll reads r up to limit bytes and fails if there is more.
func readAll(r io.Reader, limit int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return "", fmt.Errorf("couldn't read the piped input: %v", err)
	}
	if int64(len(b)) > limit {
		return "", fmt.Errorf("the piped input is larger than %d KB. Send a shorter piece of text.", limit>>10)
	}
	return string(b), nil
}

// askModel picks the model: --model when given, else the saved choice, else
// the catalog default. The catalog (cached for days) is only consulted when
// a name has to be looked up or no model was chosen.
func askModel(env Env, store *config.Store, cfg config.Config, flagModel string) (string, int) {
	q := strings.TrimSpace(flagModel)
	if q == "" {
		if s := strings.TrimSpace(cfg.Model); s != "" {
			return s, ExitOK
		}
		return models.Resolve("", loadCatalog(env, store, false)), ExitOK
	}
	if looksLikeModelID(q) {
		return q, ExitOK // a full ID: no lookup needed, the API will check it
	}
	cat := loadCatalog(env, store, false)
	m, err := cat.Match(q)
	if err != nil {
		fmt.Fprintf(env.Stderr, "featherlight: %v. Run 'featherlight models' to see the choices.\n", err)
		return "", ExitUsage
	}
	return m.ID, ExitOK
}

// looksLikeModelID reports whether s is written like a full model ID
// ("claude-haiku-4-5", "claude-3-5-sonnet-20241022").
func looksLikeModelID(s string) bool {
	if !strings.HasPrefix(s, "claude-") || strings.ContainsAny(s, " \t") {
		return false
	}
	for _, r := range s {
		if r > 0x7f {
			return false
		}
	}
	return strings.ContainsAny(s, "0123456789")
}

// askContext returns the context for the request: env.Ctx when a test set
// one, otherwise one that Ctrl-C cancels.
func askContext(env Env) (context.Context, context.CancelFunc) {
	if env.Ctx != nil {
		return context.WithCancel(env.Ctx)
	}
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// sendAsk sends the request and prints the reply.
func sendAsk(env Env, sess session, req api.MessageRequest, opt askOptions) int {
	client := sess.client
	ctx, stop := askContext(env)
	defer stop()

	isTerm, width := replyTerminal(env)
	out := newReplyWriter(env.Stdout, isTerm, width, 0)
	out.canShow = sess.out.canShow
	send := func() (*api.MessageResponse, error) {
		if !opt.noStream {
			return client.StreamMessage(ctx, req, out.WriteString)
		}
		resp, err := client.CreateMessage(ctx, req)
		if resp != nil {
			out.WriteString(resp.Text())
		}
		return resp, err
	}
	// record adds a try's tokens to this month's spending: also one that was
	// cut off or stopped, because its tokens were still used.
	record := func(r *api.MessageResponse) (usd float64, priced bool) {
		if r == nil || sess.meter == nil {
			return 0, false
		}
		usd, priced, problem := sess.meter.record(nonEmpty(r.Model, req.Model), r.Usage)
		if problem != "" {
			fmt.Fprintln(env.Stderr, "warning:", problem)
		}
		return usd, priced
	}
	resp, err := sendWithRetry(ctx, client, env.Stderr, out, send, func(lost *api.MessageResponse) { record(lost) })
	wrote := out.wrote()
	out.finish()

	usd, priced := record(resp)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			if wrote {
				fmt.Fprintln(env.Stderr, "(Stopped. The reply above is incomplete.)")
			} else {
				fmt.Fprintln(env.Stderr, "Stopped.")
			}
			return ExitInterrupted
		}
		if wrote {
			fmt.Fprintln(env.Stderr, "(The reply above is incomplete.)")
		}
		fmt.Fprintln(env.Stderr, sess.errc.paint(sgrError, "featherlight: "+api.Explain(err)))
		var ae *api.APIError
		if errors.As(err, &ae) && (ae.StatusCode == 404 || ae.Type == "not_found_error") {
			fmt.Fprintf(env.Stderr, "Model used: %s. Run 'featherlight models --refresh' to see the current list.\n", req.Model)
		}
		return ExitError
	}
	if note := resp.StopNote(); note != "" {
		fmt.Fprintln(env.Stderr, note)
		if resp.StopReason == api.StopMaxTokens {
			fmt.Fprintf(env.Stderr, "Ask again with a larger --max-tokens (this time: %d).\n", req.MaxTokens)
		}
	}
	model := nonEmpty(resp.Model, req.Model)
	if opt.usage {
		u := resp.Usage
		fmt.Fprintf(env.Stderr, "Model: %s. Tokens: %d in, %d out.", model, u.InputTokens+u.CacheReadInputTokens+u.CacheCreationInputTokens, u.OutputTokens)
		if priced {
			fmt.Fprintf(env.Stderr, " Estimated cost: %s.", cost.FormatUSD(usd))
		}
		fmt.Fprintln(env.Stderr)
	}
	if sess.meter != nil {
		if w := sess.meter.capWarning(); w != "" {
			fmt.Fprintln(env.Stderr, w)
		}
	}
	return ExitOK
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// lineEndWriter passes text through and remembers whether anything was
// written and whether it ended with a newline, so the reply always ends on
// its own line and the shell prompt doesn't run into it.
type lineEndWriter struct {
	w      io.Writer
	wrote  bool
	atEOL  bool
	failed bool
}

func (l *lineEndWriter) Write(p []byte) (int, error) {
	if len(p) == 0 || l.failed {
		return len(p), nil
	}
	n, err := l.w.Write(p)
	if n > 0 {
		l.wrote = true
		l.atEOL = p[n-1] == '\n'
	}
	if err != nil {
		// A closed pipe ("featherlight ask ... | head") shouldn't fail the
		// whole reply; stop writing and let the request finish.
		l.failed = true
	}
	return len(p), nil
}

func (l *lineEndWriter) finish() {
	if l.wrote && !l.atEOL && !l.failed {
		io.WriteString(l.w, "\n")
	}
}
