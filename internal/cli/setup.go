package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/models"
)

// keyPage is where people create an API key.
const keyPage = "https://console.anthropic.com/settings/keys"

// maxKeyAttempts is how many times the wizard asks before giving up.
const maxKeyAttempts = 3

func runSetup(env Env) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	show := fs.Bool("show", false, "show where settings are kept and which key is in use (masked)")
	keyStdin := fs.Bool("key-stdin", false, "read the API key from standard input instead of asking (for scripts)")
	forget := fs.Bool("forget-key", false, "delete the saved API key")
	autosave := fs.String("autosave", "", "`on` or off: save every chat automatically after each reply")
	budget := fs.String("context", "", "most `tokens` of conversation a chat sends with each message (a number like 20000, default, or off)")
	cache := fs.String("cache", "", "`on` or off: prompt caching in chats (cheaper follow-up messages)")
	fs.Usage = func() {
		fmt.Fprintln(env.Stderr, "Usage: featherlight setup [--show | --key-stdin | --forget-key | --autosave on|off |")
		fmt.Fprintln(env.Stderr, "                          --context <tokens>|default|off | --cache on|off]")
		fmt.Fprintln(env.Stderr)
		fmt.Fprintln(env.Stderr, "With no options, asks for your Anthropic API key and saves it so only")
		fmt.Fprintln(env.Stderr, "you can read it. "+config.EnvAPIKey+", if set, is used instead of the saved key.")
		fmt.Fprintln(env.Stderr)
		fs.PrintDefaults()
	}
	if err := fs.Parse(env.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		if looksLikeKey(fs.Arg(0)) {
			// Never echo it back: that would put the key in logs too.
			fmt.Fprintln(env.Stderr, "featherlight: don't put your API key on the command line, where it is saved in your shell history.")
			fmt.Fprintln(env.Stderr, "Run 'featherlight setup' and paste it when asked, or pipe it to 'featherlight setup --key-stdin'.")
			return ExitUsage
		}
		fmt.Fprintf(env.Stderr, "featherlight: setup doesn't take %q. Run the wizard with no arguments, or see 'featherlight setup --help'.\n", fs.Arg(0))
		return ExitUsage
	}
	n := 0
	for _, b := range []bool{*show, *keyStdin, *forget, *autosave != "", *budget != "", *cache != ""} {
		if b {
			n++
		}
	}
	if n > 1 {
		fmt.Fprintln(env.Stderr, "featherlight: use only one of --show, --key-stdin, --forget-key, --autosave, --context and --cache")
		return ExitUsage
	}

	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	switch {
	case *show:
		return setupShow(env, store)
	case *forget:
		return setupForget(env, store)
	case *keyStdin:
		return setupKeyStdin(env, store)
	case *autosave != "":
		return setupAutosave(env, store, *autosave)
	case *budget != "":
		return setupContext(env, store, *budget)
	case *cache != "":
		return setupCache(env, store, *cache)
	}
	return setupWizard(env, store)
}

func looksLikeKey(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), config.KeyPrefix)
}

func warnAll(w io.Writer, warnings []string) {
	for _, s := range warnings {
		fmt.Fprintln(w, "warning:", s)
	}
}

// setupShow prints where things are kept and which key is in use, masked.
func setupShow(env Env, store *config.Store) int {
	w := env.Stdout
	code := ExitOK
	cfg, cerr := store.Load()
	key, warns, kerr := store.ResolveKey()
	warnAll(env.Stderr, warns)

	fmt.Fprintf(w, "Settings folder: %s\n", store.Dir)
	note := ""
	if _, err := os.Stat(store.ConfigPath()); err != nil {
		note = " (not created yet; defaults in use)"
	}
	fmt.Fprintf(w, "Settings file:   %s%s\n", store.ConfigPath(), note)
	fmt.Fprintf(w, "Saved chats:     %s\n", store.ChatsDir())
	switch {
	case kerr != nil:
		fmt.Fprintf(w, "API key:         problem: %v\n", kerr)
		code = ExitError
	case !key.IsSet():
		fmt.Fprintln(w, "API key:         not set. Run 'featherlight setup' to add one.")
	default:
		fmt.Fprintf(w, "API key:         %s, from %s\n", key.Masked(), key.Source)
		if key.Source == config.SourceEnv {
			if stored, _, _ := store.StoredKey(); stored.IsSet() {
				fmt.Fprintf(w, "                 (a saved key, %s, is not used while %s is set)\n", stored.Masked(), config.EnvAPIKey)
			}
		}
	}
	if cerr != nil {
		fmt.Fprintf(w, "Settings:        problem: %v\n", cerr)
		return ExitError
	}
	model := cfg.Model
	if model == "" {
		cat, _ := models.LoadCache(store)
		if cat == nil {
			cat = models.BuiltIn()
		}
		model = cat.Default() + " (Featherlight's default)"
	}
	fmt.Fprintf(w, "Model:           %s\n", model)
	fmt.Fprintf(w, "Longest reply:   %d tokens\n", cfg.MaxTokens)
	fmt.Fprintf(w, "Colors:          %s\n", describeColors(env, chooseColor(env.Getenv, cfg.Color)))
	if cfg.Autosave {
		fmt.Fprintln(w, "Autosave:        on (every chat is saved after each reply)")
	} else {
		fmt.Fprintln(w, "Autosave:        off (chats are saved only when you type /save)")
	}
	if cfg.SpendingCap > 0 {
		fmt.Fprintf(w, "Spending cap:    %s a month (warning only; 'featherlight cost' shows spending)\n", cost.FormatUSD(cfg.SpendingCap))
	} else {
		fmt.Fprintln(w, "Spending cap:    none (set one with 'featherlight cost --cap 5')")
	}
	if cfg.HideCost {
		fmt.Fprintln(w, "Cost line:       off (type /cost in a chat to see tokens and cost)")
	} else {
		fmt.Fprintln(w, "Cost line:       on (tokens and estimated cost after each chat reply)")
	}
	fmt.Fprintf(w, "Context budget:  %s\n", describeBudget(cfg))
	if cfg.NoPromptCache {
		fmt.Fprintln(w, "Prompt caching:  off ('featherlight setup --cache on' turns it back on)")
	} else {
		fmt.Fprintln(w, "Prompt caching:  on (follow-up messages in a chat cost less)")
	}
	return code
}

// setupAutosave turns saving every chat automatically on or off.
func setupAutosave(env Env, store *config.Store, value string) int {
	var on bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "yes", "true", "1":
		on = true
	case "off", "no", "false", "0":
	default:
		fmt.Fprintf(env.Stderr, "featherlight: --autosave takes on or off, not %q\n", value)
		return ExitUsage
	}
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Fix or delete that file, then try again.")
		return ExitError
	}
	cfg.Autosave = on
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if on {
		fmt.Fprintf(env.Stdout, "Autosave is on: every chat is saved in %s after each reply.\n", store.ChatsDir())
		fmt.Fprintln(env.Stdout, "Type /save <name> in a chat to give it a name. 'featherlight chats' lists them.")
	} else {
		fmt.Fprintln(env.Stdout, "Autosave is off: chats are saved only when you type /save.")
	}
	return ExitOK
}

func setupForget(env Env, store *config.Store) int {
	had, err := store.DeleteKey()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if had {
		fmt.Fprintf(env.Stdout, "Deleted the saved API key (%s).\n", store.KeyPath())
	} else {
		fmt.Fprintln(env.Stdout, "No saved API key to delete.")
	}
	if strings.TrimSpace(env.Getenv(config.EnvAPIKey)) != "" {
		fmt.Fprintf(env.Stdout, "%s is still set in your environment, so Featherlight can still use that key.\n", config.EnvAPIKey)
	}
	return ExitOK
}

// setupKeyStdin saves a key piped in, for scripts and installers.
func setupKeyStdin(env Env, store *config.Store) int {
	b, err := io.ReadAll(io.LimitReader(env.Stdin, 4096))
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight: can't read the key from standard input:", err)
		return ExitError
	}
	_, warning, err := config.CleanKey(string(b))
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if warning != "" {
		fmt.Fprintln(env.Stderr, "warning:", warning)
	}
	return saveKeyAndSettings(env, store, string(b))
}

// saveKeyAndSettings saves the key, makes sure config.json exists, and
// reports where both went.
func saveKeyAndSettings(env Env, store *config.Store, raw string) int {
	warning, err := store.SaveKey(raw)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if warning != "" {
		fmt.Fprintln(env.Stderr, "warning:", warning)
	}
	if code := ensureSettings(env, store); code != ExitOK {
		return code
	}
	k, _, _ := store.StoredKey()
	private := ""
	if runtime.GOOS != "windows" && warning == "" {
		private = " (only your user account can read it)"
	}
	fmt.Fprintf(env.Stdout, "Saved your API key %s to %s%s.\n", k.Masked(), store.KeyPath(), private)
	if strings.TrimSpace(env.Getenv(config.EnvAPIKey)) != "" {
		fmt.Fprintf(env.Stdout, "Note: %s is set, and it is used instead of the saved key until you remove it.\n", config.EnvAPIKey)
	}
	return ExitOK
}

// ensureSettings writes config.json if it is missing. A damaged one is kept
// as config.json.broken and replaced with defaults.
func ensureSettings(env Env, store *config.Store) int {
	cfg, err := store.Load()
	if err != nil {
		var fe *config.FileError
		if !errors.As(err, &fe) || strings.Contains(err.Error(), "newer Featherlight") {
			fmt.Fprintln(env.Stderr, "featherlight:", err)
			return ExitError
		}
		backup := store.ConfigPath() + ".broken"
		if rerr := os.Rename(store.ConfigPath(), backup); rerr != nil {
			fmt.Fprintln(env.Stderr, "featherlight:", err)
			return ExitError
		}
		fmt.Fprintf(env.Stderr, "warning: the settings file was damaged; it was moved to %s and default settings were saved.\n", backup)
		cfg = config.Default()
	} else if _, serr := os.Stat(store.ConfigPath()); serr == nil {
		return ExitOK
	}
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	return ExitOK
}

// setupWizard asks for the API key, step by step.
func setupWizard(env Env, store *config.Store) int {
	p := newPrompter(env)
	w := env.Stdout
	cancelled := func() int {
		fmt.Fprintln(env.Stderr, "Setup cancelled. Nothing was changed.")
		return ExitError
	}

	fmt.Fprintln(w, "Featherlight setup")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Your settings are kept in %s\n", store.Dir)
	fmt.Fprintln(w)

	if strings.TrimSpace(env.Getenv(config.EnvAPIKey)) != "" {
		fmt.Fprintf(w, "Note: %s is set in your environment. While it is set, Featherlight\nuses it instead of the key saved here.\n\n", config.EnvAPIKey)
	}

	existing, warns, err := store.StoredKey()
	warnAll(env.Stderr, warns)
	if err != nil {
		fmt.Fprintln(env.Stderr, "warning:", err)
	}
	if existing.IsSet() {
		replace, err := p.yesNo(fmt.Sprintf("A key is already saved (%s). Replace it?", existing.Masked()), false)
		if err != nil {
			return cancelled()
		}
		if !replace {
			if code := ensureSettings(env, store); code != ExitOK {
				return code
			}
			fmt.Fprintln(w, "Kept your saved key. You're all set. To start chatting, run: featherlight")
			return ExitOK
		}
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "Featherlight talks to Claude with your own Anthropic API key.")
	fmt.Fprintf(w, "Create one at %s\n", keyPage)
	fmt.Fprintln(w, "(API use is billed by Anthropic per message, separately from a Claude.ai plan.)")
	fmt.Fprintln(w)

	for attempt := 1; attempt <= maxKeyAttempts; attempt++ {
		raw, err := p.secret("Paste your API key and press Enter (it stays hidden): ")
		if err != nil {
			return cancelled()
		}
		_, warning, err := config.CleanKey(raw)
		if err != nil {
			fmt.Fprintln(w, err)
			fmt.Fprintln(w)
			continue
		}
		if warning != "" {
			fmt.Fprintln(w, warning)
			ok, err := p.yesNo("Save it anyway?", false)
			if err != nil {
				return cancelled()
			}
			if !ok {
				fmt.Fprintln(w)
				continue
			}
		}
		cat, rejected := checkKey(env, store, raw)
		if rejected {
			fmt.Fprintln(w)
			continue
		}
		if code := saveKeyAndSettings(env, store, raw); code != ExitOK {
			return code
		}
		fmt.Fprintf(w, "Settings are in %s\n", store.ConfigPath())
		fmt.Fprintln(w)
		if cat != nil {
			setupPickModel(env, p, store, cat)
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "You're all set. To start chatting, run: featherlight")
		return ExitOK
	}
	fmt.Fprintln(env.Stderr, "No key was saved. Run 'featherlight setup' again when you have your key.")
	return ExitError
}

// checkKey tries a key with the free model-list call before it is saved.
// rejected is true when Anthropic refused the key, so the wizard can ask
// again. Any other problem (offline, overloaded) is reported, and the key is
// saved unchecked. On success the model list is cached and returned.
func checkKey(env Env, store *config.Store, raw string) (cat *models.Catalog, rejected bool) {
	key, _, err := config.CleanKey(raw)
	if err != nil {
		return nil, false
	}
	w := env.Stdout
	fmt.Fprintln(w, "Checking the key with Anthropic...")
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	ms, err := env.newClient(key).ListModels(ctx)
	var ae *api.APIError
	switch {
	case err == nil && len(ms) > 0:
		cat = &models.Catalog{FetchedAt: env.now().UTC(), Models: ms, Source: models.SourceAPI}
		if serr := models.SaveCache(store, cat); serr != nil {
			fmt.Fprintln(env.Stderr, "warning: couldn't save the model list:", serr)
		}
		fmt.Fprintf(w, "The key works. It can use %d models.\n", len(ms))
		return cat, false
	case err == nil:
		fmt.Fprintln(w, "The key works, but Anthropic listed no models for it. Saving it anyway.")
		return nil, false
	case errors.As(err, &ae) && (ae.StatusCode == http.StatusUnauthorized || ae.Type == "authentication_error"):
		fmt.Fprintln(w, "Anthropic didn't accept this key. Check that you copied all of it, and that it")
		fmt.Fprintf(w, "hasn't been deleted at %s. It was not saved.\n", keyPage)
		return nil, true
	}
	fmt.Fprintln(w, "Couldn't check the key right now:")
	fmt.Fprintln(w, "  "+strings.ReplaceAll(api.Explain(err), "\n", "\n  "))
	fmt.Fprintln(w, "It will be saved anyway. Run 'featherlight models' later to check it.")
	return nil, false
}

// setupPickModel offers the model list right after a key is checked.
// Pressing Enter (or ending input) keeps the current choice.
func setupPickModel(env Env, p *prompter, store *config.Store, cat *models.Catalog) {
	cfg, err := store.Load()
	if err != nil {
		return
	}
	w := env.Stdout
	fmt.Fprintln(w)
	if cfg.Model == "" {
		fmt.Fprintf(w, "Which model should Featherlight use? The default, %s, is the fastest\n", cat.Default())
		fmt.Fprintln(w, "and costs the least; you can change it any time with 'featherlight models'.")
	} else {
		fmt.Fprintln(w, "Which model should Featherlight use? You can change it any time with 'featherlight models'.")
	}
	fmt.Fprintln(w)
	m, ok, err := pickModel(env, p, cat, cfg.Model)
	switch {
	case err != nil:
		fmt.Fprintln(w)
		fmt.Fprintf(w, "Kept %s.\n", models.Resolve(cfg.Model, cat))
	case !ok:
		fmt.Fprintf(w, "Kept %s.\n", models.Resolve(cfg.Model, cat))
	default:
		saveModel(env, store, cfg, m.ID, m.Name())
	}
}
