package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"

	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/models"
	"github.com/jaysmith202087/featherlight/internal/version"
	"github.com/jaysmith202087/featherlight/internal/web"
)

func runServe(env Env) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	port := fs.Int("port", web.DefaultPort, "port to use; 0 picks any free one")
	noBrowser := fs.Bool("no-browser", false, "only show the link, don't open a browser")
	fs.Usage = func() {
		e := env.Stderr
		fmt.Fprintln(e, "Usage:")
		fmt.Fprintln(e, "  featherlight serve [options]")
		fmt.Fprintln(e)
		fmt.Fprintln(e, "Starts Featherlight's web page on this computer and opens it in your browser.")
		fmt.Fprintln(e, "Only this computer can connect, and only with the link shown here, which is")
		fmt.Fprintln(e, "different every time. Press Ctrl-C to stop.")
		fmt.Fprintln(e)
		fs.PrintDefaults()
	}
	if err := fs.Parse(env.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "featherlight: 'serve' doesn't take %q. See 'featherlight serve --help'.\n", fs.Arg(0))
		return ExitUsage
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(env.Stderr, "featherlight: --port must be between 0 and 65535")
		return ExitUsage
	}
	portGiven := false
	fs.Visit(func(f *flag.Flag) { portGiven = portGiven || f.Name == "port" })

	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	conv := newWebChat(env, store)
	srv, err := web.New(web.Options{
		Chat:    conv,
		Version: "Featherlight " + version.Get().Version,
		Status:  func() web.Status { return webStatus(store) },
		Log:     env.Stderr,
	})
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}

	want := -1 // the usual port, or the next free one
	if portGiven {
		want = *port
	}
	ln, err := web.Listen(want)
	if err != nil {
		if portGiven {
			fmt.Fprintf(env.Stderr, "featherlight: couldn't use port %d: %s.\n", *port, plainListenError(err))
			fmt.Fprintln(env.Stderr, "Another program may be using it. Try another number, or leave out --port.")
		} else {
			fmt.Fprintf(env.Stderr, "featherlight: couldn't start the web page: %s.\n", plainListenError(err))
			fmt.Fprintln(env.Stderr, "Try 'featherlight serve --port 0', which picks any free port.")
		}
		return ExitError
	}

	// Catch Ctrl-C before saying "press Ctrl-C".
	ctx := env.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sig := make(chan os.Signal, 1)
	defer env.interrupts(sig)()
	go func() {
		select {
		case <-sig:
			cancel()
		case <-ctx.Done():
		}
	}()

	w := env.Stdout
	link := srv.URL(ln.Addr())
	if a, ok := ln.Addr().(*net.TCPAddr); ok && !portGiven && a.Port != web.DefaultPort {
		fmt.Fprintf(w, "Port %d is busy (is Featherlight already running?), so this one uses %d.\n\n", web.DefaultPort, a.Port)
	}
	fmt.Fprintln(w, "Featherlight's web page is running. Its link, for a browser on this computer:")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  "+link)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Keep the link to yourself: it works until you stop Featherlight.")
	if st := webStatus(store); st.Problem == "" && !st.KeySet {
		fmt.Fprintln(w, "No API key is set yet: run 'featherlight setup' in another window.")
	}
	if !*noBrowser {
		if err := env.browse(link); err != nil {
			fmt.Fprintln(w, "Couldn't open a browser from here, so open the link yourself.")
		}
	}
	fmt.Fprintln(w, "To stop, press Ctrl-C here or use the Stop button on the page.")

	err = srv.Serve(ctx, ln)
	// Whatever ended it, first keep what an unfinished reply got to.
	unsaved := conv.close()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight: the web page stopped:", err)
		return ExitError
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Stopped.")
	if unsaved {
		fmt.Fprintln(w, "(The chat on the page wasn't saved.)")
	}
	return ExitOK
}

// browse opens url in a browser, or hands it to a test.
func (env Env) browse(url string) error {
	if env.openBrowser != nil {
		return env.openBrowser(url)
	}
	return web.OpenBrowser(url, env.Getenv)
}

// plainListenError drops the "listen tcp4 127.0.0.1:8899:" that Go puts in
// front of the reason.
func plainListenError(err error) string {
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		err = op.Err
	}
	var sys *os.SyscallError
	if errors.As(err, &sys) {
		err = sys.Err
	}
	return err.Error()
}

// webStatus reads the settings for the page. The key itself stays here.
func webStatus(store *config.Store) web.Status {
	cfg, err := store.Load()
	if err != nil {
		return web.Status{Problem: err.Error()}
	}
	key, _, err := store.ResolveKey()
	if err != nil {
		return web.Status{Problem: err.Error()}
	}
	// The saved list is enough here; a missing one gives the built-in default.
	cat, _ := models.LoadCache(store)
	return web.Status{KeySet: key.IsSet(), Model: models.Resolve(cfg.Model, cat)}
}
