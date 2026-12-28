package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/attach"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/lineedit"
	"github.com/jaysmith202087/featherlight/internal/textin"
	"github.com/jaysmith202087/featherlight/internal/trim"
)

// This file holds the chat commands that send more than one typed line:
// /attach and /detach (text files), /paste (several lines as one message)
// and /retry.

// prompt is "You: ", or "You [2 files]: " while files wait to be sent.
func (c *chat) prompt() string {
	p := strings.TrimSpace(chatPrompt)
	if n := len(c.files); n > 0 {
		p = fmt.Sprintf("%s [%d %s]:", strings.TrimSuffix(p, ":"), n, plural(n, "file", "files"))
	}
	return c.sess.out.paint(sgrYou, p) + " "
}

// firstWords is what the user typed in the first message, for titles and
// file names (attached files are left out).
func (c *chat) firstWords() string {
	_, text := attach.Split(c.history[0])
	return text
}

// describeFile is an attached file's name and size: "error.log, 312 lines,
// 12 KB".
func describeFile(f attach.File) string {
	n := f.Lines()
	return fmt.Sprintf("%s, %d %s, %s", f.Name, n, plural(n, "line", "lines"), sizeLabel(int64(len(f.Text))))
}

func (c *chat) cmdAttach(arg string) bool {
	out := c.env.Stdout
	if arg == "" {
		c.listFiles()
		return false
	}
	path := attachPath(arg, c.home(), runtime.GOOS == "windows")
	if sameFile(path, c.sess.store.KeyPath()) {
		c.errorf("that's the file with your API key; it must stay private, so it can't be attached.")
		return false
	}
	f, err := attach.Load(path)
	if err != nil {
		c.errorf("%s", c.printable(err.Error()))
		return false
	}
	// Attaching a file again replaces the earlier copy (it may have changed).
	files, total := []attach.File{}, len(f.Text)
	again := false
	for _, old := range c.files {
		if sameFile(old.Path, f.Path) {
			again = true
			continue
		}
		files = append(files, old)
		total += len(old.Text)
	}
	if len(files) >= attach.MaxFiles {
		c.errorf("a message can carry at most %d files. Send these first, or /detach one.", attach.MaxFiles)
		return false
	}
	if total > attach.MaxTotal {
		c.errorf("%s doesn't fit: the files on one message can add up to %d KB. Send the others first, or /detach one.",
			c.printable(f.Name), attach.MaxTotal/1000)
		return false
	}
	c.files = append(files, f)

	verb := "Attached"
	if again {
		verb = "Attached again:"
	}
	tokens := c.fileTokens(f)
	fmt.Fprintf(out, "%s %s (about %s tokens%s).\n", verb, c.printable(describeFile(f)), groupDigits(tokens), c.tokenPrice(tokens))
	if f.Encoding != textin.UTF8 {
		fmt.Fprintf(out, "(The file isn't UTF-8; it was read as %s.)\n", f.Encoding)
	}
	if strings.Contains(f.Text, "sk-ant-") {
		fmt.Fprintln(out, "Careful: this file seems to contain an Anthropic API key. /detach removes it.")
	}
	if all := c.filesTokens(); c.sess.budget > 0 && all > c.sess.budget {
		fmt.Fprintf(out, "That's more than this chat's %s-token budget, so Claude will see it with your next\n", groupDigits(c.sess.budget))
		fmt.Fprintln(out, "message but not after that. To ask follow-up questions, type /context off first.")
	}
	fmt.Fprintln(out, "It goes with your next message: type your question and press Enter.")
	return false
}

// listFiles is /attach with nothing after it.
func (c *chat) listFiles() {
	out := c.env.Stdout
	if len(c.files) == 0 {
		fmt.Fprintln(out, "Nothing is attached. Type /attach and a text file, for example:")
		if runtime.GOOS == "windows" {
			fmt.Fprintln(out, `  /attach C:\Users\me\Documents\error log.txt`)
		} else {
			fmt.Fprintln(out, "  /attach ~/Documents/error log.txt")
		}
		fmt.Fprintf(out, "(Text files only, up to %d KB each. Dragging a file onto many terminals types its path.)\n", attach.MaxFile/1000)
		return
	}
	fmt.Fprintln(out, "Going with your next message:")
	for i, f := range c.files {
		fmt.Fprintf(out, "  %d  %s\n", i+1, c.printable(describeFile(f)))
	}
	tokens := c.filesTokens()
	fmt.Fprintf(out, "Together about %s tokens%s. /detach <number> removes one, /detach all of them.\n", groupDigits(tokens), c.tokenPrice(tokens))
}

// stillAttached reminds the user, after /new or /load, of files that will go
// with the next message.
func (c *chat) stillAttached() {
	if n := len(c.files); n > 0 {
		fmt.Fprintf(c.env.Stdout, "Still attached: %d %s, for your next message. (/detach removes %s.)\n",
			n, plural(n, "file", "files"), plural(n, "it", "them"))
	}
}

func (c *chat) cmdDetach(arg string) bool {
	out := c.env.Stdout
	n := len(c.files)
	if n == 0 {
		fmt.Fprintln(out, "Nothing is attached.")
		return false
	}
	if arg == "" || strings.EqualFold(arg, "all") {
		c.files = nil
		fmt.Fprintf(out, "Removed %d %s.\n", n, plural(n, "file", "files"))
		return false
	}
	at := -1
	if i, err := strconv.Atoi(arg); err == nil && i >= 1 && i <= n {
		at = i - 1
	}
	for i, f := range c.files {
		if at < 0 && strings.EqualFold(f.Name, arg) {
			at = i
		}
	}
	if at < 0 {
		c.errorf("no attached file is called %q. Type /attach to see them.", arg)
		return false
	}
	name := c.files[at].Name
	c.files = append(append([]attach.File{}, c.files[:at]...), c.files[at+1:]...)
	fmt.Fprintf(out, "Removed %s.\n", c.printable(name))
	return false
}

// fileTokens estimates the tokens f adds to a message.
func (c *chat) fileTokens(f attach.File) int {
	return c.est.Scale(trim.Estimate(f.Block().Text))
}

func (c *chat) filesTokens() int {
	n := 0
	for _, f := range c.files {
		n += c.fileTokens(f)
	}
	return n
}

// tokenPrice is ", $0.0123" for sending tokens to the current model, or ""
// if its price isn't known.
func (c *chat) tokenPrice(tokens int) string {
	if c.sess.meter == nil {
		return ""
	}
	p, ok := c.sess.meter.prices.Lookup(c.sess.model)
	if !ok {
		return ""
	}
	return ", " + cost.FormatUSD(p.Cost(api.Usage{InputTokens: tokens}))
}

// attachPath turns what the user typed after /attach into a path. Terminals
// type a dragged file's path in quotes, or (on macOS and Linux) with a
// backslash before spaces and other special characters.
func attachPath(arg, home string, windows bool) string {
	p := strings.TrimSpace(arg)
	if n := len(p); n >= 2 && (p[0] == '"' || p[0] == '\'') && p[n-1] == p[0] {
		p = p[1 : n-1]
	} else if !windows && strings.Contains(p, `\`) && !fileExists(expandHome(p, home)) {
		p = unescapeShell(p)
	}
	return expandHome(p, home)
}

// expandHome replaces "~" at the start of p with the home folder.
func expandHome(p, home string) string {
	if home != "" && (strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`)) {
		return filepath.Join(home, p[2:])
	}
	return p
}

// unescapeShell removes the backslashes a shell-style path has before
// special characters: "My\ notes\ \(1\).txt" -> "My notes (1).txt".
func unescapeShell(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// sameFile reports whether a and b are the same existing file, also through
// links or different spellings of the path.
func sameFile(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// Lines that end /paste.
const (
	pasteSend   = "/end"
	pasteCancel = "/cancel"
)

// cmdPaste reads lines until "/end" and sends them as one message, with
// whatever followed /paste (a question about the text) in front. It works in
// every console, including Windows', where a paste arrives as separate
// lines.
func (c *chat) cmdPaste(arg string) bool {
	out := c.env.Stdout
	if c.in.interactive {
		fmt.Fprintf(out, "Paste or type your text. Then type %s on a line by itself to send it, or %s.\n", pasteSend, pasteCancel)
	}
	var lines []string
	size, tooLong := len(arg), 0
read:
	for {
		line, err := c.in.read("| ")
		switch {
		case errors.Is(err, lineedit.ErrInterrupted):
			fmt.Fprintln(out, "Canceled. Nothing was sent.")
			return false
		case errors.Is(err, io.EOF):
			break read // Ctrl-D, or the end of a script: send what there is
		case err != nil:
			c.errorf("%v", err)
			return false
		}
		tooLong += c.in.dropped()
		text, ok := c.decode(line)
		if !ok {
			// Leaving part of the text out silently would be worse; keep
			// reading so the rest isn't sent line by line, then stop.
			tooLong++
			continue
		}
		text = strings.TrimPrefix(text, "\uFEFF")
		// A bracketed paste arrives as one "line" that may end in /end.
		for _, l := range strings.Split(text, "\n") {
			switch strings.ToLower(strings.TrimSpace(l)) {
			case pasteSend:
				break read
			case pasteCancel:
				fmt.Fprintln(out, "Canceled. Nothing was sent.")
				return false
			}
			size += len(l) + 1
			if size > MaxChatLine {
				tooLong += len(l) + 1 // keep reading, stop keeping
				continue
			}
			lines = append(lines, strings.TrimRight(l, "\r"))
		}
	}
	if tooLong > 0 {
		c.errorf("nothing was sent: part of the text was too long or couldn't be read. Put it in a file and use /attach.")
		return false
	}
	text := strings.TrimRight(strings.Join(lines, "\n"), " \t\n")
	text = strings.TrimLeft(text, "\n") // keep the first line's indent
	if strings.TrimSpace(text) == "" {
		fmt.Fprintln(out, "There was no text, so nothing was sent.")
		return false
	}
	if arg != "" {
		text = arg + "\n\n" + text
	}
	c.in.history.Add(text)
	c.outgoing = text
	return false
}

func (c *chat) cmdRetry(string) bool {
	if c.unsent == "" {
		fmt.Fprintln(c.env.Stdout, "There is no failed message to send again.")
		return false
	}
	c.outgoing = c.unsent
	return false
}

// howToGetBack tells the user how to get a message that wasn't kept back.
// The Windows console's own history (Up) holds single lines only.
func (c *chat) howToGetBack(text string) string {
	if c.in.editor == nil && strings.Contains(text, "\n") {
		return "Type /retry to send your message again."
	}
	return "Press Up to get your message back."
}

func (c *chat) howToResend(text string) string {
	s := "Press Up to get it back and send it again."
	if c.in.editor == nil && strings.Contains(text, "\n") {
		s = "Type /retry to send it again."
	}
	if n := len(c.files); n > 0 {
		s += fmt.Sprintf(" (%d %s still attached.)", n, plural(n, "file is", "files are"))
	}
	return s
}
