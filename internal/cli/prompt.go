package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/term"
)

// errCancelled means the user pressed Ctrl-C or input ran out (Ctrl-D,
// Ctrl-Z, or the end of piped input).
var errCancelled = errors.New("cancelled")

// prompter asks questions on the terminal. One prompter wraps one input
// stream, so piped answers (in tests and scripts) are read line by line.
type prompter struct {
	in   *bufio.Reader
	file *os.File // the input as a terminal, or nil
	out  io.Writer
	err  io.Writer
}

func newPrompter(env Env) *prompter {
	p := &prompter{in: bufio.NewReader(env.Stdin), out: env.Stdout, err: env.Stderr}
	if f, ok := env.Stdin.(*os.File); ok && term.IsTerminal(f) {
		p.file = f
	}
	return p
}

// readLine reads one line without its line ending.
func (p *prompter) readLine() (string, error) {
	s, err := p.in.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && s != "") {
		if errors.Is(err, io.EOF) {
			return "", errCancelled
		}
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// line shows prompt and returns the answer.
func (p *prompter) line(prompt string) (string, error) {
	fmt.Fprint(p.out, prompt)
	s, err := p.readLine()
	if err != nil {
		fmt.Fprintln(p.out)
	}
	return s, err
}

// yesNo asks a yes/no question; an empty answer gives def.
func (p *prompter) yesNo(prompt string, def bool) (bool, error) {
	hint := " [y/N] "
	if def {
		hint = " [Y/n] "
	}
	for {
		s, err := p.line(prompt + hint)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "":
			return def, nil
		case "y", "yes", "s", "si", "sí":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Fprintln(p.out, "Please answer y or n.")
	}
}

// secret shows prompt and reads an answer without showing it on screen. If
// the input isn't a terminal (a pipe or file), it is read as it comes.
func (p *prompter) secret(prompt string) (string, error) {
	fmt.Fprint(p.out, prompt)
	if p.file == nil {
		s, err := p.readLine()
		if err != nil {
			fmt.Fprintln(p.out)
		}
		return s, err
	}
	restore, err := term.EchoOff(p.file)
	if err != nil {
		fmt.Fprintln(p.out)
		fmt.Fprintln(p.err, "(This terminal can't hide typing, so the key will show as you paste it.)")
		return p.line("> ")
	}
	defer restore()

	// Read in the background so Ctrl-C can put the terminal back the way
	// it was before the program exits; otherwise typing stays invisible.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := p.readLine()
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		if runtime.GOOS == "windows" || r.err != nil {
			// The Windows console doesn't echo Enter when echo is off.
			fmt.Fprintln(p.out)
		}
		return r.s, r.err
	case <-sig:
		restore()
		fmt.Fprintln(p.out)
		return "", errCancelled
	}
}
