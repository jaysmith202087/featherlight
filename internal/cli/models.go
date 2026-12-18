package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/models"
	"github.com/jaysmith202087/featherlight/internal/version"
)

// listTimeout bounds the model-list request. It is small and free, but old
// laptops on hotel Wi-Fi can be slow to connect.
const listTimeout = 45 * time.Second

// newClient returns an API client for key, honouring a test override.
func (env Env) newClient(key string) *api.Client {
	if env.NewClient != nil {
		return env.NewClient(key)
	}
	return api.New(key, "featherlight/"+version.Get().Version)
}

func (env Env) now() time.Time {
	if env.Now != nil {
		return env.Now()
	}
	return time.Now()
}

func runModels(env Env) int {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	refresh := fs.Bool("refresh", false, "fetch the list from Anthropic now instead of using the saved one")
	fs.Usage = func() {
		e := env.Stderr
		fmt.Fprintln(e, "Usage:")
		fmt.Fprintln(e, "  featherlight models [--refresh]     list the models you can use")
		fmt.Fprintln(e, "  featherlight models use <model>     choose a model (a number from the list, a name like")
		fmt.Fprintln(e, "                                      \"sonnet\", or a full model ID)")
		fmt.Fprintln(e, "  featherlight models pick            choose from a numbered menu")
		fmt.Fprintln(e, "  featherlight models reset           go back to Featherlight's default (the newest fast,")
		fmt.Fprintln(e, "                                      low-cost model)")
		fmt.Fprintln(e)
		fmt.Fprintf(e, "The list is saved and fetched again after %d days.\n", int(models.CacheTTL.Hours()/24))
		fmt.Fprintln(e)
		fs.PrintDefaults()
	}
	// Allow flags after the sub-command too ("models pick --refresh").
	args := env.Args
	var sub []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return ExitOK
			}
			return ExitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		sub = append(sub, fs.Arg(0))
		args = fs.Args()[1:]
	}

	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	action := ""
	if len(sub) > 0 {
		action = sub[0]
	}
	switch action {
	case "", "list", "ls":
		if len(sub) > 1 {
			fmt.Fprintf(env.Stderr, "featherlight: 'models' doesn't take %q. Did you mean 'featherlight models use %s'?\n", sub[1], sub[1])
			return ExitUsage
		}
		return modelsList(env, store, *refresh)
	case "use", "set":
		if len(sub) < 2 {
			fmt.Fprintln(env.Stderr, "featherlight: say which model, for example 'featherlight models use haiku' or 'featherlight models use 2'.")
			return ExitUsage
		}
		return modelsUse(env, store, strings.Join(sub[1:], " "), *refresh)
	case "pick", "choose":
		if len(sub) > 1 {
			fmt.Fprintln(env.Stderr, "featherlight: 'models pick' takes no arguments")
			return ExitUsage
		}
		return modelsPick(env, store, *refresh)
	case "reset", "default":
		if len(sub) > 1 {
			fmt.Fprintln(env.Stderr, "featherlight: 'models reset' takes no arguments")
			return ExitUsage
		}
		return modelsReset(env, store)
	}
	// "featherlight models sonnet" is a likely shortcut for "use sonnet",
	// but changing settings by accident would be worse than asking.
	fmt.Fprintf(env.Stderr, "featherlight: unknown models command %q. To choose a model, run 'featherlight models use %s'.\n", action, strings.Join(sub, " "))
	return ExitUsage
}

// loadCatalog returns the model list, fetching it when the saved one is old
// or refresh is set. Problems are printed as warnings; the result is always
// usable (at worst the built-in list).
func loadCatalog(env Env, store *config.Store, refresh bool) *models.Catalog {
	key, warns, kerr := store.ResolveKey()
	warnAll(env.Stderr, warns)
	var lister models.Lister
	if kerr == nil && key.IsSet() {
		lister = env.newClient(key.Value())
	}
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	cat, err := models.Get(ctx, store, lister, refresh, env.now())
	var ce *models.CacheError
	switch {
	case err == nil:
	case errors.As(err, &ce):
		fmt.Fprintln(env.Stderr, "warning:", err)
	case kerr != nil:
		fmt.Fprintln(env.Stderr, "warning:", kerr)
	case errors.Is(err, api.ErrNoAPIKey):
		fmt.Fprintln(env.Stderr, "No API key is set yet, so this is Featherlight's built-in list. Run 'featherlight setup' to add your key.")
	default:
		fmt.Fprintf(env.Stderr, "Couldn't fetch the model list, so this is the %s.\n%s\n", cat.Source, api.Explain(err))
	}
	return cat
}

func modelsList(env Env, store *config.Store, refresh bool) int {
	cfg, cerr := store.Load()
	if cerr != nil {
		fmt.Fprintln(env.Stderr, "warning:", cerr)
	}
	cat := loadCatalog(env, store, refresh)
	printCatalog(env.Stdout, cat, cfg.Model)
	fmt.Fprintln(env.Stdout)
	fmt.Fprintln(env.Stdout, "Choose one with 'featherlight models use <number or name>' or 'featherlight models pick'.")
	return ExitOK
}

// printCatalog writes the numbered model list, marking the default and the
// model in use (chosen; empty means the default).
func printCatalog(w io.Writer, cat *models.Catalog, chosen string) {
	def := cat.Default()
	inUse := models.Resolve(chosen, cat)
	header := "Models"
	switch cat.Source {
	case models.SourceAPI, models.SourceCache, models.SourceStale:
		header += fmt.Sprintf(" (%s, fetched %s)", cat.Source, cat.FetchedAt.Local().Format("2006-01-02"))
	default:
		header += " (" + cat.Source.String() + ")"
	}
	fmt.Fprintln(w, header+":")
	sorted := models.Sorted(cat.Models)
	nameW, idW := 0, 0
	for _, m := range sorted {
		if n := utf8.RuneCountInString(m.Name()); n > nameW {
			nameW = n
		}
		if n := len(m.ID); n > idW {
			idW = n
		}
	}
	numW := len(fmt.Sprint(len(sorted)))
	for i, m := range sorted {
		mark := " "
		if m.ID == inUse {
			mark = "*"
		}
		var notes []string
		if l := models.TierOf(m.ID).Label(); l != "" {
			notes = append(notes, l)
		}
		if m.ID == def {
			notes = append(notes, "default")
		}
		pad := nameW - utf8.RuneCountInString(m.Name())
		line := fmt.Sprintf("%s %*d  %s%s  %-*s  %s", mark, numW, i+1, m.Name(), strings.Repeat(" ", pad), idW, m.ID, strings.Join(notes, ", "))
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if _, ok := cat.Find(inUse); !ok {
		fmt.Fprintf(w, "* In use: %s, which isn't in this list.", inUse)
		if cat.Source == models.SourceAPI || cat.Source == models.SourceCache {
			fmt.Fprint(w, " It may have been retired; choose another model.")
		}
		fmt.Fprintln(w)
	} else {
		fmt.Fprintln(w, "* = in use")
	}
}

func modelsUse(env Env, store *config.Store, query string, refresh bool) int {
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	cat := loadCatalog(env, store, refresh)
	m, merr := cat.Match(query)
	if merr != nil {
		id := strings.TrimSpace(query)
		// Offline with no saved list, a full model ID can't be checked;
		// trust it rather than block the user.
		if cat.Source != models.SourceBuiltIn || !strings.HasPrefix(id, "claude-") || strings.ContainsAny(id, " \t") {
			fmt.Fprintln(env.Stderr, "featherlight:", merr)
			fmt.Fprintln(env.Stderr, "Run 'featherlight models' to see the list.")
			return ExitError
		}
		fmt.Fprintf(env.Stderr, "warning: couldn't check %q against Anthropic's list; using it as typed.\n", id)
		m = api.ModelInfo{ID: id}
	}
	return saveModel(env, store, cfg, m.ID, m.Name())
}

func modelsReset(env Env, store *config.Store) int {
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	cfg.Model = ""
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	cat, _ := models.LoadCache(store)
	if cat == nil {
		cat = models.BuiltIn()
	}
	fmt.Fprintf(env.Stdout, "Using Featherlight's default model (now %s).\n", cat.Default())
	return ExitOK
}

func modelsPick(env Env, store *config.Store, refresh bool) int {
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	cat := loadCatalog(env, store, refresh)
	p := newPrompter(env)
	m, ok, err := pickModel(env, p, cat, cfg.Model)
	if err != nil {
		fmt.Fprintln(env.Stderr, "No change.")
		return ExitError
	}
	if !ok {
		fmt.Fprintf(env.Stdout, "Kept %s.\n", models.Resolve(cfg.Model, cat))
		return ExitOK
	}
	return saveModel(env, store, cfg, m.ID, m.Name())
}

// pickModel shows the list and asks for a choice. ok is false when the user
// pressed Enter to keep the current model. err is errCancelled on Ctrl-C or
// end of input, or after three answers that don't match.
func pickModel(env Env, p *prompter, cat *models.Catalog, chosen string) (m api.ModelInfo, ok bool, err error) {
	printCatalog(env.Stdout, cat, chosen)
	current := models.Resolve(chosen, cat)
	for tries := 0; tries < 3; tries++ {
		s, err := p.line(fmt.Sprintf("Pick a number or name, or press Enter to keep %s: ", current))
		if err != nil {
			return api.ModelInfo{}, false, err
		}
		if strings.TrimSpace(s) == "" {
			return api.ModelInfo{}, false, nil
		}
		m, merr := cat.Match(s)
		if merr == nil {
			return m, true, nil
		}
		fmt.Fprintln(env.Stdout, merr)
	}
	return api.ModelInfo{}, false, errCancelled
}

// saveModel stores the chosen model in config.json.
func saveModel(env Env, store *config.Store, cfg config.Config, id, name string) int {
	cfg.Model = id
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if name != "" && name != id {
		fmt.Fprintf(env.Stdout, "Now using %s (%s).\n", name, id)
	} else {
		fmt.Fprintf(env.Stdout, "Now using %s.\n", id)
	}
	if t := models.TierOf(id); t == models.TierCapable {
		fmt.Fprintln(env.Stdout, "Note: this is one of the most expensive models. Replies cost several times more than with a fast model.")
	}
	return ExitOK
}
