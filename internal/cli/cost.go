package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
)

// maxSpendingCap is the largest monthly cap accepted, in dollars.
const maxSpendingCap = 100000

// meter prices each reply, adds it to this month's total in spending.json
// and says when the monthly spending cap is near or reached. It is shared
// by chat and ask. Problems with the files never stop a reply: they are
// reported once and the estimate goes on in memory.
type meter struct {
	store  *config.Store
	prices cost.Table
	cap    float64 // monthly cap in dollars, 0 = none
	now    func() time.Time

	// pricesErr is a problem with prices.json (the built-in prices are used).
	pricesErr error
	// saveFailed is set once a problem saving spending.json was reported.
	saveFailed bool
	// month is this month's total after the last reply.
	month cost.Month
	// level is the cap level last warned about, so each warning is given
	// once per session.
	level int
}

// newMeter reads the price table. A broken prices.json is reported by
// whoever shows it (pricesErr); the built-in prices are used meanwhile.
func newMeter(env Env, store *config.Store, cfg config.Config) *meter {
	m := &meter{store: store, cap: cfg.SpendingCap, now: env.now}
	if store != nil {
		m.prices, m.pricesErr = cost.LoadFile(pricesPath(store))
	} else {
		m.prices = cost.Default()
	}
	return m
}

func pricesPath(store *config.Store) string { return filepath.Join(store.Dir, cost.PricesFileName) }

// estimate prices one reply without recording it.
func (m *meter) estimate(model string, u api.Usage) (float64, bool) {
	return m.prices.Estimate(model, u)
}

// record prices one reply and adds it to this month's total. It returns the
// estimate (ok is false when the model has no price) and any problem
// saving the total, worded for people (reported only the first time).
func (m *meter) record(model string, u api.Usage) (usd float64, ok bool, problem string) {
	usd, ok = m.estimate(model, u)
	if u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheCreationInputTokens == 0 && u.CacheReadInputTokens == 0 {
		return usd, ok, "" // nothing was billed (the request never reached Claude)
	}
	if m.store == nil {
		return usd, ok, ""
	}
	l, err := m.loadLedger()
	if err != nil && !m.saveFailed {
		problem = fmt.Sprintf("%v; starting this month's total again", err)
	}
	m.month = l.Add(m.now(), usd, ok)
	if err := m.store.WriteFile(cost.SpendingFileName, l.Marshal()); err != nil && !m.saveFailed {
		m.saveFailed = true
		problem = fmt.Sprintf("couldn't save this month's spending total: %v", err)
	} else if problem != "" {
		m.saveFailed = true
	}
	return usd, ok, problem
}

// loadLedger reads spending.json (empty if missing).
func (m *meter) loadLedger() (cost.Ledger, error) {
	b, err := m.store.ReadFile(cost.SpendingFileName)
	if errors.Is(err, os.ErrNotExist) {
		return cost.ParseLedger(nil)
	}
	if err != nil {
		l, _ := cost.ParseLedger(nil)
		return l, err
	}
	return cost.ParseLedger(b)
}

// capWarning returns a warning when this month's total has newly reached
// 80% of the cap, or the cap itself; "" otherwise. Each level is warned
// about once per session.
func (m *meter) capWarning() string {
	lvl := cost.CapLevel(m.month.USD, m.cap)
	if lvl <= m.level {
		return ""
	}
	m.level = lvl
	spent, capS := cost.FormatUSD(m.month.USD), cost.FormatUSD(m.cap)
	if lvl == cost.CapOver {
		return fmt.Sprintf("Spending cap reached: about %s used this month, and your cap is %s. "+
			"Featherlight will keep working; change the cap with 'featherlight cost --cap'.", spent, capS)
	}
	return fmt.Sprintf("Heads-up: about %s of your %s monthly spending cap is used (%d%%).",
		spent, capS, int(math.Floor(100*m.month.USD/m.cap)))
}

// overCap reports whether this month's total (as last read or recorded)
// is at or over the cap.
func (m *meter) overCap() bool { return cost.CapLevel(m.month.USD, m.cap) == cost.CapOver }

// startMonth reads this month's total so far, so a chat started after the
// cap was reached can say so before the first message.
func (m *meter) startMonth() {
	if m.store == nil {
		return
	}
	if l, err := m.loadLedger(); err == nil {
		m.month = l.Month(m.now())
	}
}

// usageLine is the short line shown after a reply: tokens and the estimate.
func usageLine(u api.Usage, usd float64, priced bool) string {
	s := groupDigits(cost.PromptTokens(u)) + " in"
	if u.CacheReadInputTokens > 0 {
		s += " (" + groupDigits(u.CacheReadInputTokens) + " from cache)"
	}
	s += ", " + groupDigits(u.OutputTokens) + " out"
	if priced {
		s += ", about " + cost.FormatUSD(usd)
	}
	return "(" + s + ")"
}

// ---- featherlight cost ----

func costUsage(env Env, fs *flag.FlagSet) {
	e := env.Stderr
	fmt.Fprintln(e, "Usage: featherlight cost [--prices | --edit-prices | --cap DOLLARS|off | --line on|off | --reset]")
	fmt.Fprintln(e)
	fmt.Fprintln(e, "With no options, shows what Featherlight estimates you spent this month and")
	fmt.Fprintln(e, "in earlier months, and your monthly spending cap.")
	fmt.Fprintln(e, "Estimates come from the token counts Claude reports and a price list you can")
	fmt.Fprintln(e, "edit (--edit-prices). Your real bill is on https://console.anthropic.com,")
	fmt.Fprintln(e, "which can also set a hard monthly limit.")
	fmt.Fprintln(e)
	fs.PrintDefaults()
}

func runCost(env Env) int {
	fs := flag.NewFlagSet("cost", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	prices := fs.Bool("prices", false, "show the price list used for estimates")
	edit := fs.Bool("edit-prices", false, "create prices.json (a copy of the price list) for you to edit, and show where it is")
	capArg := fs.String("cap", "", "set a monthly spending `cap` in US dollars, e.g. 5 (off: no cap); Featherlight warns at 80% and 100%")
	line := fs.String("line", "", "`on` or off: show tokens and cost after each reply in a chat")
	reset := fs.Bool("reset", false, "set this month's estimated total back to zero")
	fs.Usage = func() { costUsage(env, fs) }
	if err := fs.Parse(env.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "featherlight: cost doesn't take %q. See 'featherlight cost --help'.\n", fs.Arg(0))
		return ExitUsage
	}
	n := 0
	for _, b := range []bool{*prices, *edit, *capArg != "", *line != "", *reset} {
		if b {
			n++
		}
	}
	if n > 1 {
		fmt.Fprintln(env.Stderr, "featherlight: use only one of --prices, --edit-prices, --cap, --line and --reset")
		return ExitUsage
	}
	store, err := config.Open(env.Getenv)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	switch {
	case *capArg != "":
		return costSetCap(env, store, *capArg)
	case *line != "":
		return costSetLine(env, store, *line)
	}
	cfg, cerr := store.Load()
	if cerr != nil {
		fmt.Fprintln(env.Stderr, "warning:", cerr)
	}
	m := newMeter(env, store, cfg)
	switch {
	case *prices:
		return costPrices(env, store, m, cfg)
	case *edit:
		return costEditPrices(env, store, m)
	case *reset:
		return costReset(env, m)
	}
	return costSummary(env, store, m, cfg)
}

// parseCap reads a cap: "5", "$5", "12.50", "off", "0", "none".
func parseCap(s string) (float64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	switch t {
	case "off", "none", "no", "0":
		return 0, nil
	}
	t = strings.TrimSpace(strings.TrimPrefix(t, "$"))
	t = strings.ReplaceAll(t, ",", "")
	v, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("--cap takes an amount of US dollars such as 5 or 12.50, or off (not %q)", s)
	}
	if v > maxSpendingCap {
		return 0, fmt.Errorf("--cap can be at most %d dollars", maxSpendingCap)
	}
	return math.Round(v*100) / 100, nil
}

func costSetCap(env Env, store *config.Store, arg string) int {
	v, err := parseCap(arg)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitUsage
	}
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Fix or delete that file, then try again.")
		return ExitError
	}
	cfg.SpendingCap = v
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if v == 0 {
		fmt.Fprintln(env.Stdout, "No monthly spending cap: Featherlight won't warn about spending.")
		return ExitOK
	}
	fmt.Fprintf(env.Stdout, "Monthly spending cap: %s. Featherlight warns at 80%% and when it is reached.\n", cost.FormatUSD(v))
	m := newMeter(env, store, cfg)
	m.startMonth()
	fmt.Fprintf(env.Stdout, "This month so far: about %s.\n", cost.FormatUSD(m.month.USD))
	fmt.Fprintln(env.Stdout, "It's a warning based on estimates, not a hard limit. To be sure, also set a")
	fmt.Fprintln(env.Stdout, "spend limit on https://console.anthropic.com (Settings, Limits).")
	return ExitOK
}

func costSetLine(env Env, store *config.Store, value string) int {
	var show bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "yes", "true", "1":
		show = true
	case "off", "no", "false", "0":
	default:
		fmt.Fprintf(env.Stderr, "featherlight: --line takes on or off, not %q\n", value)
		return ExitUsage
	}
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Fix or delete that file, then try again.")
		return ExitError
	}
	cfg.HideCost = !show
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if show {
		fmt.Fprintln(env.Stdout, "Chats now show the tokens used and the estimated cost after each reply.")
	} else {
		fmt.Fprintln(env.Stdout, "Chats no longer show tokens and cost after each reply. Type /cost to see them.")
	}
	return ExitOK
}

func costSummary(env Env, store *config.Store, m *meter, cfg config.Config) int {
	w := env.Stdout
	l, err := m.loadLedger()
	if err != nil {
		fmt.Fprintln(env.Stderr, "warning:", err)
	}
	now := env.now()
	this := l.Month(now)
	fmt.Fprintf(w, "Estimated spending this month (%s): %s", now.Format("January 2006"), cost.FormatUSD(this.USD))
	fmt.Fprintf(w, " over %d %s\n", this.Replies, plural(this.Replies, "reply", "replies"))
	if this.Unpriced > 0 {
		fmt.Fprintf(w, "  plus %d %s from models with no price in the list (not counted)\n", this.Unpriced, plural(this.Unpriced, "reply", "replies"))
	}
	if cfg.SpendingCap > 0 {
		pct := int(math.Floor(100 * this.USD / cfg.SpendingCap))
		state := ""
		switch cost.CapLevel(this.USD, cfg.SpendingCap) {
		case cost.CapOver:
			state = " - reached"
		case cost.CapNear:
			state = " - nearly reached"
		}
		fmt.Fprintf(w, "Monthly spending cap: %s (%d%% used%s)\n", cost.FormatUSD(cfg.SpendingCap), pct, state)
	} else {
		fmt.Fprintln(w, "Monthly spending cap: none. Set one with: featherlight cost --cap 5")
	}
	var earlier []string
	for _, k := range l.Keys() {
		if k == cost.MonthKey(now) {
			continue
		}
		t, _ := time.Parse("2006-01", k)
		mo := l.Months[k]
		earlier = append(earlier, fmt.Sprintf("  %-15s %10s  (%d %s)", t.Format("January 2006"), cost.FormatUSD(mo.USD), mo.Replies, plural(mo.Replies, "reply", "replies")))
	}
	if len(earlier) > 0 {
		fmt.Fprintln(w, "Earlier months:")
		for _, s := range earlier {
			fmt.Fprintln(w, s)
		}
	}
	fmt.Fprintln(w)
	printPriceSource(env, store, m)
	fmt.Fprintln(w, "These are estimates from Featherlight's own requests on this computer.")
	fmt.Fprintln(w, "Your real bill: https://console.anthropic.com (Usage and Cost).")
	return ExitOK
}

func printPriceSource(env Env, store *config.Store, m *meter) {
	w := env.Stdout
	switch {
	case m.pricesErr != nil:
		fmt.Fprintf(env.Stderr, "warning: %s: %v. Using the built-in prices.\n", pricesPath(store), m.pricesErr)
	case m.prices.Custom:
		fmt.Fprintf(w, "Prices: built-in list (%s) with your changes from %s\n", cost.DefaultsDate, pricesPath(store))
	default:
		fmt.Fprintf(w, "Prices: built-in list from %s. See them with 'featherlight cost --prices'.\n", cost.DefaultsDate)
	}
}

func costPrices(env Env, store *config.Store, m *meter, cfg config.Config) int {
	w := env.Stdout
	fmt.Fprintln(w, "Prices in US dollars per million tokens:")
	fmt.Fprintf(w, "  %-20s %9s %9s %12s %11s\n", "Model", "Input", "Output", "Cache write", "Cache read")
	for _, p := range m.prices.Sorted() {
		name := p.Name
		if name == "" {
			name = p.Model
		}
		fmt.Fprintf(w, "  %-20s %9s %9s %12s %11s\n", name, cost.FormatRate(p.Input), cost.FormatRate(p.Output),
			cost.FormatRate(rateOr(p.CacheWrite, p.Input*1.25)), cost.FormatRate(rateOr(p.CacheRead, p.Input*0.1)))
		if p.Long != nil {
			fmt.Fprintf(w, "  %-20s %9s %9s %12s %11s\n", fmt.Sprintf("  over %dk prompt", p.LongAbove/1000),
				cost.FormatRate(p.Long.Input), cost.FormatRate(p.Long.Output),
				cost.FormatRate(rateOr(p.Long.CacheWrite, p.Long.Input*1.25)), cost.FormatRate(rateOr(p.Long.CacheRead, p.Long.Input*0.1)))
		}
	}
	if cfg.Model != "" {
		if _, ok := m.prices.Lookup(cfg.Model); !ok {
			fmt.Fprintf(w, "Your model, %s, has no price in this list: add it with 'featherlight cost --edit-prices'.\n", cfg.Model)
		}
	}
	printPriceSource(env, store, m)
	fmt.Fprintf(w, "Anthropic's current prices: %s\n", cost.PricingPage)
	return ExitOK
}

func rateOr(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}

func costEditPrices(env Env, store *config.Store, m *meter) int {
	w := env.Stdout
	p := pricesPath(store)
	if fileExists(p) {
		fmt.Fprintf(w, "Your price list is %s\n", p)
		if m.pricesErr != nil {
			fmt.Fprintf(env.Stderr, "featherlight: it has a problem: %v\n", m.pricesErr)
			fmt.Fprintln(env.Stderr, "Until it's fixed, the built-in prices are used. Delete the file to start again.")
			return ExitError
		}
		fmt.Fprintln(w, "Open it in a text editor, change the numbers, and save. Delete it to go back to the built-in prices.")
		return ExitOK
	}
	b := cost.Template()
	if runtime.GOOS == "windows" {
		// Notepad before Windows 10 1809 shows LF-only files as one line.
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	}
	if err := os.MkdirAll(store.Dir, 0o700); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if err := config.WriteFileAtomic(p, b, 0o600); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	fmt.Fprintf(w, "Created %s\n", p)
	fmt.Fprintln(w, "Open it in a text editor (Notepad, TextEdit, nano...), change the numbers")
	fmt.Fprintln(w, "(dollars per million tokens) or add a model, and save. Delete it to go back")
	fmt.Fprintln(w, "to the built-in prices. 'featherlight cost --prices' shows the result.")
	return ExitOK
}

func costReset(env Env, m *meter) int {
	l, err := m.loadLedger()
	if err != nil {
		fmt.Fprintln(env.Stderr, "warning:", err)
	}
	delete(l.Months, cost.MonthKey(env.now()))
	if err := m.store.WriteFile(cost.SpendingFileName, l.Marshal()); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	fmt.Fprintln(env.Stdout, "This month's estimated total is back to zero. Earlier months are kept.")
	return ExitOK
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
