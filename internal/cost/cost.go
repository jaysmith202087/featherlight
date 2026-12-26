// Package cost turns the token counts the API reports into an estimated
// price in US dollars, using a price table the user can edit, and keeps a
// small per-month spending total for the spending-cap warning.
//
// Everything here is an estimate made on this computer from Featherlight's
// own requests. The real bill is on the Anthropic Console (Usage and Cost
// pages), which also lets people set a hard monthly spend limit.
package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
)

// PricesFileName is the user-editable price table in the settings folder.
const PricesFileName = "prices.json"

// PricesVersion is the prices.json format this build reads and writes.
const PricesVersion = 1

// PricingPage is where Anthropic publishes its prices.
const PricingPage = "https://platform.claude.com/docs/en/about-claude/pricing"

// DefaultsDate is when the built-in prices were copied from PricingPage.
const DefaultsDate = "2026-12-25"

// Rates are prices in US dollars per million tokens.
type Rates struct {
	// Input is the price of ordinary (uncached) input tokens.
	Input float64 `json:"input"`
	// Output is the price of tokens Claude writes.
	Output float64 `json:"output"`
	// CacheWrite is the price of input written to the prompt cache (the
	// 5-minute cache, which is what Featherlight uses). 0 means 1.25 x Input.
	CacheWrite float64 `json:"cache_write,omitempty"`
	// CacheRead is the price of input read from the prompt cache. 0 means
	// 0.1 x Input.
	CacheRead float64 `json:"cache_read,omitempty"`
}

// cacheWrite and cacheRead fill in the usual multipliers when a rate was
// left out of prices.json.
func (r Rates) cacheWrite() float64 {
	if r.CacheWrite > 0 {
		return r.CacheWrite
	}
	return r.Input * 1.25
}

func (r Rates) cacheRead() float64 {
	if r.CacheRead > 0 {
		return r.CacheRead
	}
	return r.Input * 0.1
}

// Cost is the price of one request's usage at these rates.
func (r Rates) Cost(u api.Usage) float64 {
	return (float64(u.InputTokens)*r.Input +
		float64(u.OutputTokens)*r.Output +
		float64(u.CacheCreationInputTokens)*r.cacheWrite() +
		float64(u.CacheReadInputTokens)*r.cacheRead()) / 1e6
}

// Price is the price of one model, or of a family of model IDs.
type Price struct {
	// Model is a model ID or the start of one: "claude-haiku-4-5" also
	// covers "claude-haiku-4-5-20251001". The longest match wins.
	Model string `json:"model"`
	// Name is a friendly name, for the price list.
	Name string `json:"name,omitempty"`
	Rates
	// LongAbove and Long: requests whose prompt (all input tokens,
	// cached or not) is over LongAbove tokens are priced at Long instead.
	// Claude Haiku 5.5 is priced like this.
	LongAbove int    `json:"long_above,omitempty"`
	Long      *Rates `json:"long,omitempty"`
}

// Cost is the price of one request's usage.
func (p Price) Cost(u api.Usage) float64 {
	if p.Long != nil && p.LongAbove > 0 && PromptTokens(u) > p.LongAbove {
		return p.Long.Cost(u)
	}
	return p.Rates.Cost(u)
}

// CacheSavings is how much less u cost because of prompt caching than the
// same request would have cost without it: what was read from the cache at
// a tenth of the price, less the extra quarter paid for what was written to
// it. It is negative while cache writes haven't been reused yet.
func (p Price) CacheSavings(u api.Usage) float64 {
	r := p.Rates
	if p.Long != nil && p.LongAbove > 0 && PromptTokens(u) > p.LongAbove {
		r = *p.Long
	}
	return (float64(u.CacheReadInputTokens)*(r.Input-r.cacheRead()) -
		float64(u.CacheCreationInputTokens)*(r.cacheWrite()-r.Input)) / 1e6
}

// PromptTokens is every input token of a request: uncached, written to the
// cache and read from it.
func PromptTokens(u api.Usage) int {
	return u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
}

// Table is a price list, as kept in prices.json.
type Table struct {
	Version int     `json:"version"`
	Note    string  `json:"note,omitempty"`
	Prices  []Price `json:"prices"`
	// Custom is set when some prices came from the user's prices.json.
	Custom bool `json:"-"`
}

// Lookup finds the price for a model ID: the entry whose Model is the
// longest match for the start of the ID, ending at a "-" or at the end.
// "claude-opus-4" covers "claude-opus-4-20250514" but an entry for
// "claude-opus-4-5" wins for "claude-opus-4-5-20251101". Case and spaces
// around the ID are ignored.
func (t Table) Lookup(model string) (Price, bool) {
	id := strings.ToLower(strings.TrimSpace(model))
	best, found := Price{}, false
	for _, p := range t.Prices {
		m := strings.ToLower(strings.TrimSpace(p.Model))
		if m == "" || !strings.HasPrefix(id, m) {
			continue
		}
		if len(id) > len(m) && id[len(m)] != '-' && m[len(m)-1] != '-' {
			continue // "claude-opus-4" must not match "claude-opus-45"
		}
		if !found || len(m) > len(best.Model) {
			best, found = p, true
		}
	}
	return best, found
}

// Estimate prices usage for model. ok is false when the table has no price
// for the model (the cost is then unknown, not zero).
func (t Table) Estimate(model string, u api.Usage) (usd float64, ok bool) {
	p, ok := t.Lookup(model)
	if !ok {
		return 0, false
	}
	return p.Cost(u), true
}

// Default returns the built-in price list, copied from Anthropic's pricing
// page on DefaultsDate.
func Default() Table {
	r := func(in, out, write, read float64) Rates {
		return Rates{Input: in, Output: out, CacheWrite: write, CacheRead: read}
	}
	return Table{
		Version: PricesVersion,
		Note:    "US dollars per million tokens, from " + PricingPage + " on " + DefaultsDate + ".",
		Prices: []Price{
			{Model: "claude-fable-5-2", Name: "Claude Fable 5.2", Rates: r(8, 40, 10, 0.20)},
			{Model: "claude-mythos-5-2", Name: "Claude Mythos 5.2", Rates: r(8, 40, 10, 0.20)},
			{Model: "claude-fable-5-1", Name: "Claude Fable 5.1", Rates: r(10, 50, 12.50, 0.25)},
			{Model: "claude-mythos-5-1", Name: "Claude Mythos 5.1", Rates: r(10, 50, 12.50, 0.25)},
			{Model: "claude-fable-5", Name: "Claude Fable 5", Rates: r(10, 50, 12.50, 1)},
			{Model: "claude-mythos-5", Name: "Claude Mythos 5", Rates: r(10, 50, 12.50, 1)},
			{Model: "claude-opus-5-6", Name: "Claude Opus 5.6", Rates: r(4, 20, 5, 0.20)},
			{Model: "claude-opus-5-5", Name: "Claude Opus 5.5", Rates: r(4, 20, 5, 0.20)},
			{Model: "claude-opus-5", Name: "Claude Opus 5", Rates: r(5, 25, 6.25, 0.50)},
			{Model: "claude-opus-4-8", Name: "Claude Opus 4.8", Rates: r(5, 25, 6.25, 0.50)},
			{Model: "claude-opus-4-7", Name: "Claude Opus 4.7", Rates: r(5, 25, 6.25, 0.50)},
			{Model: "claude-opus-4-6", Name: "Claude Opus 4.6", Rates: r(5, 25, 6.25, 0.50)},
			{Model: "claude-opus-4-5", Name: "Claude Opus 4.5", Rates: r(5, 25, 6.25, 0.50)},
			{Model: "claude-opus-4-1", Name: "Claude Opus 4.1", Rates: r(15, 75, 18.75, 1.50)},
			{Model: "claude-opus-4", Name: "Claude Opus 4", Rates: r(15, 75, 18.75, 1.50)},
			{Model: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Rates: r(2, 10, 2.50, 0.10)},
			{Model: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Rates: r(2, 10, 2.50, 0.10)},
			{Model: "claude-sonnet-5", Name: "Claude Sonnet 5", Rates: r(2, 10, 2.50, 0.20)},
			{Model: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6", Rates: r(3, 15, 3.75, 0.30)},
			{Model: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", Rates: r(3, 15, 3.75, 0.30)},
			{Model: "claude-sonnet-4", Name: "Claude Sonnet 4", Rates: r(3, 15, 3.75, 0.30)},
			{Model: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Rates: r(0.10, 0.50, 0.125, 0.01),
				LongAbove: 100000, Long: &Rates{Input: 0.50, Output: 2.50, CacheWrite: 0.625, CacheRead: 0.05}},
			{Model: "claude-haiku-4-5", Name: "Claude Haiku 4.5", Rates: r(1, 5, 1.25, 0.10)},
			// Older models some accounts may still reach.
			{Model: "claude-3-7-sonnet", Name: "Claude Sonnet 3.7", Rates: r(3, 15, 3.75, 0.30)},
			{Model: "claude-3-5-sonnet", Name: "Claude Sonnet 3.5", Rates: r(3, 15, 3.75, 0.30)},
			{Model: "claude-3-5-haiku", Name: "Claude Haiku 3.5", Rates: r(0.80, 4, 1, 0.08)},
			{Model: "claude-3-opus", Name: "Claude Opus 3", Rates: r(15, 75, 18.75, 1.50)},
			{Model: "claude-3-haiku", Name: "Claude Haiku 3", Rates: r(0.25, 1.25, 0.30, 0.03)},
		},
	}
}

// maxPricesFile caps how much of prices.json is read.
const maxPricesFile = 64 << 10

// Parse reads a prices.json file. Prices in it are laid over the built-in
// ones: an entry for a model replaces the built-in entry for the same
// model, and new entries are added. So a user can fix one price, or add a
// model Featherlight doesn't know yet, and still get updated built-in
// prices for everything else when Featherlight is updated.
func Parse(b []byte) (Table, error) {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var user Table
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&user); err != nil {
		return Default(), fmt.Errorf("the price list isn't valid JSON (%v)", plainJSONError(err, b))
	}
	if user.Version > PricesVersion {
		return Default(), fmt.Errorf("the price list was written by a newer Featherlight (format %d; this one knows %d)", user.Version, PricesVersion)
	}
	for i, p := range user.Prices {
		if err := p.check(); err != nil {
			return Default(), fmt.Errorf("price %d in the list: %v", i+1, err)
		}
	}
	t := Default()
	t.Custom = len(user.Prices) > 0
	for _, p := range user.Prices {
		replaced := false
		for i := range t.Prices {
			if strings.EqualFold(t.Prices[i].Model, strings.TrimSpace(p.Model)) {
				t.Prices[i], replaced = p, true
			}
		}
		if !replaced {
			t.Prices = append(t.Prices, p)
		}
	}
	return t, nil
}

// check refuses entries that would give nonsense estimates.
func (p Price) check() error {
	m := strings.TrimSpace(p.Model)
	if m == "" {
		return errors.New(`"model" is missing`)
	}
	if strings.ContainsAny(m, " \t") {
		return fmt.Errorf("model %q has a space in it", m)
	}
	if err := p.Rates.check(m); err != nil {
		return err
	}
	if p.Long != nil {
		if p.LongAbove <= 0 {
			return fmt.Errorf("model %q has \"long\" prices but no \"long_above\" token count", m)
		}
		return p.Long.check(m)
	}
	if p.LongAbove < 0 {
		return fmt.Errorf("model %q: \"long_above\" can't be negative", m)
	}
	return nil
}

func (r Rates) check(model string) error {
	for _, v := range []struct {
		name string
		x    float64
	}{{"input", r.Input}, {"output", r.Output}, {"cache_write", r.CacheWrite}, {"cache_read", r.CacheRead}} {
		if math.IsNaN(v.x) || math.IsInf(v.x, 0) || v.x < 0 {
			return fmt.Errorf("model %q: %q must be a number of dollars, 0 or more", model, v.name)
		}
		if v.x > 10000 {
			return fmt.Errorf("model %q: %q is %v dollars per million tokens, which looks wrong", model, v.name, v.x)
		}
	}
	return nil
}

// plainJSONError adds the line number to a JSON syntax error, since people
// edit this file by hand in Notepad.
func plainJSONError(err error, b []byte) string {
	var se *json.SyntaxError
	if errors.As(err, &se) {
		line := 1 + bytes.Count(b[:clamp(int(se.Offset), len(b))], []byte("\n"))
		return fmt.Sprintf("line %d: %v", line, se)
	}
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		line := 1 + bytes.Count(b[:clamp(int(te.Offset), len(b))], []byte("\n"))
		field := te.Field
		if i := strings.LastIndexByte(field, '.'); i >= 0 {
			field = field[i+1:] // "prices.0.output" -> "output"
		}
		want := "number"
		if te.Type != nil && te.Type.Kind().String() == "string" {
			want = "text in quotes"
		} else if te.Type != nil && te.Type.Kind().String() == "struct" {
			want = "{ ... } section"
		}
		return fmt.Sprintf("line %d: %q should be a %s", line, field, want)
	}
	return err.Error()
}

func clamp(n, max int) int {
	if n < 0 {
		return 0
	}
	if n > max {
		return max
	}
	return n
}

// Template is the starter prices.json written for people to edit: the
// built-in list with an explanation. Lines are LF; editors on every OS
// handle that except very old Notepad, so callers on Windows may convert.
func Template() []byte {
	t := Default()
	t.Note = "Prices in US dollars per million tokens. Edit a number, or add a model by copying an entry. " +
		"Featherlight uses these only for its own estimates. Built-in prices are from " + PricingPage + " on " + DefaultsDate + ". " +
		"Delete this file to go back to the built-in prices."
	b, _ := json.MarshalIndent(t, "", "  ")
	return append(b, '\n')
}

// LoadFile reads the price table: path (prices.json) laid over the built-in
// prices. A missing file is not an error. On any other problem the built-in
// prices are returned with the error, so estimates keep working.
func LoadFile(path string) (Table, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	defer f.Close()
	b := make([]byte, maxPricesFile+1)
	n, _ := readFull(f, b)
	if n > maxPricesFile {
		return Default(), fmt.Errorf("the price list is larger than %d KB", maxPricesFile>>10)
	}
	if len(bytes.TrimSpace(b[:n])) == 0 {
		return Default(), nil
	}
	return Parse(b[:n])
}

func readFull(f *os.File, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := f.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// Sorted returns the prices in list order: by name, so models of a family
// stay together.
func (t Table) Sorted() []Price {
	ps := append([]Price(nil), t.Prices...)
	sort.SliceStable(ps, func(i, j int) bool { return label(ps[i]) < label(ps[j]) })
	return ps
}

func label(p Price) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Model
}

// FormatUSD writes an amount of dollars for people: whole cents for amounts
// of a dollar or more ("$1.23"), and enough decimals to see small amounts
// ("$0.0042"). Amounts too small to show are "<$0.0001".
func FormatUSD(x float64) string {
	switch {
	case math.IsNaN(x) || math.IsInf(x, 0):
		return "$?"
	case x < 0:
		return "-" + FormatUSD(-x)
	case x == 0:
		return "$0.00"
	case x < 0.00005:
		return "<$0.0001"
	case x < 0.995:
		s := strconv.FormatFloat(x, 'f', 4, 64)
		// Keep at least 2 decimals: "$0.5000" -> "$0.50", "$0.0042" stays.
		for strings.HasSuffix(s, "0") && len(s) > len("0.00") {
			s = s[:len(s)-1]
		}
		return "$" + s
	default:
		return "$" + groupThousands(strconv.FormatFloat(x, 'f', 2, 64))
	}
}

// FormatRate writes a price per million tokens without trailing zeros:
// 0.125 -> "$0.125", 5 -> "$5", 18.75 -> "$18.75".
func FormatRate(x float64) string {
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s)-i == 2 {
		s += "0" // "$0.5" -> "$0.50"
	}
	return "$" + s
}

func groupThousands(s string) string {
	whole, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		whole, frac = s[:i], s[i:]
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return whole + frac
}
