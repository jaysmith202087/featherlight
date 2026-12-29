package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jaysmith202087/featherlight/internal/chats"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// This file holds the 'featherlight chats' command (list, show, export and
// open saved chats) and the helpers it shares with the chat's /load and
// /export commands and with 'chat --resume'.

func chatsUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  featherlight chats [--all]                 list saved chats, newest first")
	fmt.Fprintln(w, "  featherlight chats show <chat>             print a chat as Markdown")
	fmt.Fprintln(w, "  featherlight chats export <chat> [file]    save a chat as a Markdown (.md) file")
	fmt.Fprintln(w, "  featherlight chats open <chat>             carry on with a chat (same as chat --resume)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "<chat> is a number from the list, a name, or the path of a chat file.")
	fmt.Fprintln(w, "'featherlight chat --continue' carries on with the newest one.")
	fmt.Fprintln(w, "Chats are saved with /save in a chat, or after every reply if you turn on")
	fmt.Fprintln(w, "'featherlight setup --autosave on'.")
}

func runChats(env Env) int {
	args := env.Args
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = strings.ToLower(args[0]), args[1:]
	}
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-help" {
			chatsUsage(env.Stdout)
			return ExitOK
		}
	}
	switch sub {
	case "list", "ls":
		return chatsList(env, args)
	case "show", "cat", "print":
		return chatsShow(env, args)
	case "export":
		return chatsExport(env, args)
	case "open", "resume", "continue":
		if len(args) == 0 {
			if sub == "continue" {
				return runChat(env.withArgs("--continue"))
			}
			fmt.Fprintln(env.Stderr, "featherlight: say which chat to open, for example: featherlight chats open 1")
			return ExitUsage
		}
		// A name with spaces needs no quotes: it ends at the first option.
		n := 1
		for n < len(args) && !strings.HasPrefix(args[n], "-") {
			n++
		}
		name := strings.Join(args[:n], " ")
		return runChat(env.withArgs(append([]string{"--resume", name}, args[n:]...)...))
	case "help":
		chatsUsage(env.Stdout)
		return ExitOK
	}
	fmt.Fprintf(env.Stderr, "featherlight: 'chats' has no %q. Run 'featherlight chats --help'.\n", sub)
	return ExitUsage
}

// withArgs returns env with its arguments replaced.
func (env Env) withArgs(args ...string) Env {
	env.Args = args
	return env
}

// openStore opens the settings folder (no API key needed).
func openStore(env Env) (*config.Store, bool) {
	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return nil, false
	}
	return store, true
}

func chatsList(env Env, args []string) int {
	fs := flag.NewFlagSet("chats", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	all := fs.Bool("all", false, "list every saved chat, not just the newest 20")
	fs.Usage = func() { chatsUsage(env.Stderr) }
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "featherlight: 'chats' doesn't take %q. Run 'featherlight chats --help'.\n", fs.Arg(0))
		return ExitUsage
	}
	store, ok := openStore(env)
	if !ok {
		return ExitError
	}
	dir := store.ChatsDir()
	l, err := chats.List(dir)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	w := env.Stdout
	if len(l) == 0 {
		fmt.Fprintf(w, "No saved chats yet (they go in %s).\n", dir)
		fmt.Fprintln(w, "Type /save in a chat to keep it, or turn on 'featherlight setup --autosave on'.")
		return ExitOK
	}
	fmt.Fprintf(w, "Saved chats, newest first (in %s):\n", dir)
	printChatList(w, l, *all, "", plainName)
	if !*all && len(l) > maxListed {
		fmt.Fprintf(w, "  ... and %d older ones ('featherlight chats --all' lists them).\n", len(l)-maxListed)
	}
	fmt.Fprintln(w, "Open one with: featherlight chats open <number or name>")
	fmt.Fprintln(w, "Read one with: featherlight chats show <number or name>")
	return ExitOK
}

// printChatList prints numbered entries (at most maxListed unless all),
// marking the one at current with "*". name makes a file name printable.
func printChatList(w io.Writer, l []chats.Entry, all bool, current string, name func(string) string) {
	shown := l
	if !all && len(shown) > maxListed {
		shown = shown[:maxListed]
	}
	numW := len(strconv.Itoa(len(shown)))
	for i, e := range shown {
		mark := " "
		if current != "" && e.Path == current {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %*d  %s  %7s  %s\n", mark, numW, i+1, e.Updated.Local().Format("2006-01-02 15:04"), sizeLabel(e.Size), name(e.Name))
	}
}

// sizeLabel is a file size people can read: "812 B", "14 KB", "2.3 MB".
func sizeLabel(n int64) string {
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10) + " B"
	case n < 1000*1000:
		return strconv.FormatInt((n+500)/1000, 10) + " KB"
	default:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + " MB"
	}
}

// plainName drops control characters from a file name before printing it.
func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return '?'
		}
		return r
	}, s)
}

// openChatArg finds and reads the chat named on the command line.
func openChatArg(env Env, store *config.Store, arg string) (string, *chats.Chat, bool) {
	path, err := resolveChat(store.ChatsDir(), homeDir(env), arg, nil)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return "", nil, false
	}
	ch, err := chats.Load(path)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", explainLoad(err, arg, "featherlight chats"))
		return "", nil, false
	}
	return path, ch, true
}

// explainLoad turns a failed chats.Load into a message; list is the
// command that lists the saved chats.
func explainLoad(err error, arg, list string) string {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("there is no saved chat called %q. Type %s to see the list.", arg, list)
	}
	return "couldn't open the chat: " + err.Error()
}

func chatsShow(env Env, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, "featherlight: say which chat to show, for example: featherlight chats show 1")
		return ExitUsage
	}
	store, ok := openStore(env)
	if !ok {
		return ExitError
	}
	_, ch, ok := openChatArg(env, store, strings.Join(args, " "))
	if !ok {
		return ExitError
	}
	// Printed with plain "\n" line ends, which is what consoles and pipes
	// expect on every system.
	env.Stdout.Write(chats.Markdown(ch, chats.MarkdownOptions{Location: time.Local}))
	return ExitOK
}

func chatsExport(env Env, args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(env.Stderr, "featherlight: usage: featherlight chats export <chat> [file.md]")
		if len(args) > 2 {
			fmt.Fprintln(env.Stderr, "Put quotes around a name with spaces, or use the chat's number from 'featherlight chats'.")
		}
		return ExitUsage
	}
	store, ok := openStore(env)
	if !ok {
		return ExitError
	}
	path, ch, ok := openChatArg(env, store, args[0])
	if !ok {
		return ExitError
	}
	var dest string
	if len(args) == 2 {
		p, err := chats.ExpandPathExt(args[1], homeDir(env), chats.MarkdownExt)
		if err != nil {
			fmt.Fprintln(env.Stderr, "featherlight:", err)
			return ExitUsage
		}
		dest = p
	} else {
		dest = markdownPathFor(path)
	}
	if err := writeMarkdown(dest, ch); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight: couldn't export the chat:", err)
		return ExitError
	}
	fmt.Fprintf(env.Stdout, "Exported %d messages to %s\n", len(ch.Messages), dest)
	return ExitOK
}

// markdownPathFor is where a chat saved at jsonPath is exported by default:
// next to it, with ".md" instead of ".json".
func markdownPathFor(jsonPath string) string {
	return strings.TrimSuffix(jsonPath, filepath.Ext(jsonPath)) + chats.MarkdownExt
}

// writeMarkdown saves ch as Markdown at path, creating the folder if needed.
// On Windows the file gets CRLF line ends so old Notepad shows it properly.
func writeMarkdown(path string, ch *chats.Chat) error {
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return fmt.Errorf("%s is a folder; add a file name", path)
	}
	if !strings.EqualFold(filepath.Ext(path), chats.MarkdownExt) && strings.EqualFold(filepath.Ext(path), chats.Ext) {
		return errors.New("an export can't be a .json file (that's where chats are saved); use a .md name")
	}
	data := chats.Markdown(ch, chats.MarkdownOptions{CRLF: runtime.GOOS == "windows", Location: time.Local})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return &config.FileError{Path: filepath.Dir(path), Problem: "can't create the folder: " + config.PlainOSError(err), Err: err}
	}
	return config.WriteFileAtomic(path, data, 0o600)
}

// homeDir is the user's home folder, for "~" in paths ("" if unknown).
func homeDir(env Env) string {
	if runtime.GOOS == "windows" {
		if h := env.Getenv("USERPROFILE"); h != "" {
			return h
		}
	}
	return env.Getenv("HOME")
}

// resolveChat finds the saved chat arg refers to: a number from the list
// (listed, or the folder's current list when listed is nil), the path of a
// file, or a name in the chats folder (any case). The file may not exist;
// chats.Load reports that.
func resolveChat(dir, home, arg string, listed []chats.Entry) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", errors.New("say which chat: a number from the list or a name")
	}
	if n, err := strconv.Atoi(arg); err == nil {
		if listed == nil {
			l, lerr := chats.List(dir)
			if lerr != nil {
				return "", lerr
			}
			listed = l
		}
		if n >= 1 && n <= len(listed) {
			return listed[n-1].Path, nil
		}
		// A chat may really be called "3".
		if p, ok := chats.Find(dir, arg+chats.Ext); ok {
			return p, nil
		}
		if len(listed) == 0 {
			return "", fmt.Errorf("there are no saved chats yet (they go in %s)", dir)
		}
		return "", fmt.Errorf("there is no chat number %d; the list has %d", n, len(listed))
	}
	if chats.IsPath(arg) {
		return chats.ExpandPath(arg, home)
	}
	n, err := chats.FileName(arg)
	if err != nil {
		return "", err
	}
	p, _ := chats.Find(dir, n)
	return p, nil
}
