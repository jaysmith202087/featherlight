// Package cli parses Featherlight's command line and runs the chosen command.
//
// Run takes its arguments and output streams as parameters (instead of
// reading os.Args and writing to os.Stdout directly) so every command can be
// tested without starting a process.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/version"
)

// Exit codes returned by Run.
const (
	ExitOK    = 0 // success
	ExitError = 1 // the command ran and failed
	ExitUsage = 2 // the command line was wrong
)

// Env is what a command can touch: its arguments, input and output streams
// and environment variables.
type Env struct {
	Args   []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Getenv reads an environment variable. Tests replace it so they never
	// see the developer's real settings or API key.
	Getenv func(string) string
	// NewClient makes the API client for a key. nil means a client for the
	// real API; tests point it at a local server so they never go online.
	NewClient func(key string) *api.Client
	// Now returns the current time; nil means time.Now.
	Now func() time.Time
	// Ctx, when set, is used for requests instead of a context that Ctrl-C
	// cancels. Tests use it to simulate Ctrl-C.
	Ctx context.Context

	// forceEditor makes chat use the line editor on Stdin as if it were a
	// terminal in raw mode, so tests can type keys at it.
	forceEditor bool
	// forceTerminal makes replies print as on a terminal forceWidth
	// columns wide (0: unknown width), so tests can check wrapping.
	forceTerminal bool
	forceWidth    int
	// forceConsole, when set, is used for stdout and stderr instead of
	// looking at the real terminal, so tests can check colors and the
	// character fallback.
	forceConsole *console
	// notifyInterrupt delivers Ctrl-C to c until the returned function is
	// called. nil means the real signal (os/signal); tests send their own.
	notifyInterrupt func(c chan<- os.Signal) (stop func())
	// clearScreen, when set, is called by /clear instead of clearing the
	// real terminal.
	clearScreen func()
	// openBrowser, when set, is called by serve instead of starting a real
	// browser.
	openBrowser func(url string) error
}

// interrupts starts delivering Ctrl-C presses to c and returns the function
// that stops it.
func (env Env) interrupts(c chan<- os.Signal) func() {
	if env.notifyInterrupt != nil {
		return env.notifyInterrupt(c)
	}
	signal.Notify(c, os.Interrupt)
	return func() { signal.Stop(c) }
}

// command is one sub-command, such as "version".
type command struct {
	name    string
	aliases []string
	summary string
	run     func(env Env) int
}

// commands returns every sub-command, in the order help lists them.
func commands() []command {
	return []command{
		{name: "chat", summary: "Chat with Claude in this window (the default)", run: runChat},
		{name: "chats", summary: "List, read, export and reopen saved chats", run: runChats},
		{name: "ask", summary: "Ask Claude one question and print the reply", run: runAsk},
		{name: "serve", summary: "Open Featherlight's web page in your browser", run: runServe},
		{name: "setup", summary: "Save your Anthropic API key and settings", run: runSetup},
		{name: "models", summary: "List the Claude models and choose one", run: runModels},
		{name: "cost", summary: "Show estimated spending, prices and the spending cap", run: runCost},
		{name: "help", aliases: []string{"-h", "--help", "-help"}, summary: "Show this help", run: runHelp},
		{name: "version", aliases: []string{"-v", "--version", "-version"}, summary: "Print version and build details", run: runVersion},
	}
}

// Run executes the command line args (without the program name) with the
// process's environment variables and returns a process exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return RunEnv(Env{Args: args, Stdin: stdin, Stdout: stdout, Stderr: stderr, Getenv: os.Getenv})
}

// RunEnv is Run with every input spelled out; env.Args holds the command line
// without the program name. A nil Getenv means os.Getenv.
func RunEnv(env Env) int {
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	args, stderr := env.Args, env.Stderr
	if len(args) == 0 {
		return runChat(env) // plain "featherlight" starts a chat
	}
	name, rest := args[0], args[1:]
	cmd, ok := lookup(name)
	if !ok {
		fmt.Fprintf(stderr, "featherlight: unknown command %q\n", name)
		if s := suggest(name); s != "" {
			fmt.Fprintf(stderr, "Did you mean %q?\n", s)
		}
		fmt.Fprintln(stderr, "Run 'featherlight help' to see the commands.")
		return ExitUsage
	}
	env.Args = rest
	return cmd.run(env)
}

func lookup(name string) (command, bool) {
	for _, c := range commands() {
		if c.name == name {
			return c, true
		}
		for _, a := range c.aliases {
			if a == name {
				return c, true
			}
		}
	}
	return command{}, false
}

// suggest returns the command name closest to a mistyped one, or "" if
// nothing is close (edit distance above 2).
func suggest(name string) string {
	best, bestDist := "", 3
	for _, c := range commands() {
		if d := editDistance(strings.ToLower(name), c.name); d < bestDist {
			best, bestDist = c.name, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// min3 avoids the min builtin, which Go 1.20 doesn't have.
func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

func runHelp(env Env) int {
	w := env.Stdout
	fmt.Fprintln(w, "Featherlight - chat with Claude on old laptops, using your own Anthropic API key.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  featherlight                       start a chat")
	fmt.Fprintln(w, "  featherlight <command> [arguments]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	cmds := commands()
	width := 0
	for _, c := range cmds {
		if len(c.name) > width {
			width = len(c.name)
		}
	}
	sort.SliceStable(cmds, func(i, j int) bool { return cmds[i].name < cmds[j].name })
	for _, c := range cmds {
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Getting started:")
	fmt.Fprintln(w, "  featherlight setup                 save your Anthropic API key")
	fmt.Fprintln(w, "  featherlight                       chat with Claude (type /quit to leave)")
	fmt.Fprintln(w, `  featherlight ask "your question"   ask one question`)
	fmt.Fprintln(w, "  featherlight chat --continue       carry on with your last saved chat")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Add --help after a command for its options.")
	fmt.Fprintln(w, "Project home: https://github.com/jaysmith202087/featherlight")
	return ExitOK
}

func runVersion(env Env) int {
	if len(env.Args) > 0 {
		fmt.Fprintln(env.Stderr, "featherlight: 'version' takes no arguments")
		return ExitUsage
	}
	printVersion(env.Stdout, version.Get())
	return ExitOK
}

// printVersion writes the version line, which computers the build is for,
// and the legacy-build warning when there is one.
func printVersion(w io.Writer, info version.Info) {
	fmt.Fprintln(w, info.String())
	if s := info.Systems(); s != "" {
		fmt.Fprintf(w, "Built for: %s\n", s)
	}
	if n := info.Notice(); n != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, n)
	}
}
