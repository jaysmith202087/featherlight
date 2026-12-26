package cost

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func TestLookupLongestPrefix(t *testing.T) {
	tab := Default()
	cases := map[string]string{
		"claude-haiku-4-5":            "claude-haiku-4-5",
		"claude-haiku-4-5-20251001":   "claude-haiku-4-5",
		"CLAUDE-Haiku-4-5 ":           "claude-haiku-4-5",
		"claude-opus-4-20250514":      "claude-opus-4",
		"claude-opus-4-1-20250805":    "claude-opus-4-1",
		"claude-opus-4-5-20251101":    "claude-opus-4-5",
		"claude-opus-5":               "claude-opus-5",
		"claude-opus-5-5":             "claude-opus-5-5",
		"claude-opus-5-9":             "claude-opus-5", // a new point release: family price
		"claude-sonnet-5-6":           "claude-sonnet-5-6",
		"claude-3-5-haiku-20241022":   "claude-3-5-haiku",
		"claude-3-haiku-20240307":     "claude-3-haiku",
		"claude-3-5-sonnet-20241022":  "claude-3-5-sonnet",
		"claude-fable-5-2":            "claude-fable-5-2",
		"claude-haiku-5-5-20261001xx": "claude-haiku-5-5",
	}
	for id, want := range cases {
		p, ok := tab.Lookup(id)
		if !ok || p.Model != want {
			t.Errorf("Lookup(%q) = %q, %v; want %q", id, p.Model, ok, want)
		}
	}
	for _, id := range []string{"", "gpt-4", "claude-opus-45", "claude-haiku", "claude-opus-4x"} {
		if p, ok := tab.Lookup(id); ok {
			t.Errorf("Lookup(%q) found %q, want none", id, p.Model)
		}
	}
}

func TestCost(t *testing.T) {
	tab := Default()
	// stream_ok.sse: 12 in, 21 out on Haiku 4.5 ($1 / $5).
	usd, ok := tab.Estimate("claude-haiku-4-5", api.Usage{InputTokens: 12, OutputTokens: 21})
	if !ok || !near(usd, (12*1+21*5)/1e6) {
		t.Errorf("haiku 4.5 = %v, %v", usd, ok)
	}
	// Cache reads and writes use their own prices.
	u := api.Usage{InputTokens: 1000, OutputTokens: 500, CacheCreationInputTokens: 2000, CacheReadInputTokens: 10000}
	usd, _ = tab.Estimate("claude-sonnet-4-6", u)
	want := (1000*3 + 500*15 + 2000*3.75 + 10000*0.30) / 1e6
	if !near(usd, want) {
		t.Errorf("sonnet 4.6 with cache = %v, want %v", usd, want)
	}
	// Missing cache prices default to 1.25x / 0.1x of input.
	r := Rates{Input: 2, Output: 10}
	if got := r.Cost(api.Usage{CacheCreationInputTokens: 1e6, CacheReadInputTokens: 1e6}); !near(got, 2.5+0.2) {
		t.Errorf("default cache multipliers = %v", got)
	}
	if _, ok := tab.Estimate("some-other-model", u); ok {
		t.Error("unknown model priced")
	}
}

func TestLongContextPricing(t *testing.T) {
	tab := Default()
	short := api.Usage{InputTokens: 100000, OutputTokens: 1000}
	usd, _ := tab.Estimate("claude-haiku-5-5", short)
	if !near(usd, (100000*0.10+1000*0.50)/1e6) {
		t.Errorf("100k prompt = %v (should use the normal price)", usd)
	}
	// Over 100k counting cache reads: the whole request uses long prices.
	long := api.Usage{InputTokens: 1, CacheReadInputTokens: 100000, OutputTokens: 1000}
	usd, _ = tab.Estimate("claude-haiku-5-5", long)
	if !near(usd, (1*0.50+100000*0.05+1000*2.50)/1e6) {
		t.Errorf("long prompt = %v", usd)
	}
}

func TestDefaultTableIsValid(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Default().Prices {
		if err := p.check(); err != nil {
			t.Errorf("%s: %v", p.Model, err)
		}
		if seen[p.Model] {
			t.Errorf("%s listed twice", p.Model)
		}
		seen[p.Model] = true
		if p.Output < p.Input {
			t.Errorf("%s: output cheaper than input", p.Model)
		}
	}
	// The default model must have a price, or new users see no estimates.
	if _, ok := Default().Lookup("claude-haiku-4-5"); !ok {
		t.Error("no price for the fallback default model")
	}
}

func TestTemplateRoundTrips(t *testing.T) {
	b := Template()
	if !json.Valid(b) {
		t.Fatal("template isn't JSON")
	}
	tab, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(tab.Prices) != len(Default().Prices) {
		t.Errorf("template has %d prices, default %d", len(tab.Prices), len(Default().Prices))
	}
	p, _ := tab.Lookup("claude-haiku-5-5")
	if p.Long == nil || p.LongAbove != 100000 {
		t.Errorf("long prices lost: %+v", p)
	}
}

func TestParseOverlaysDefaults(t *testing.T) {
	in := "\uFEFF" + `{"version":1,"prices":[
		{"model":"claude-haiku-4-5","input":2,"output":8},
		{"model":"my-proxy-model","name":"Local","input":0.5,"output":1}
	]}`
	tab, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !tab.Custom {
		t.Error("Custom not set")
	}
	p, _ := tab.Lookup("claude-haiku-4-5-20251001")
	if p.Input != 2 || p.Output != 8 {
		t.Errorf("user price not used: %+v", p)
	}
	if _, ok := tab.Lookup("my-proxy-model"); !ok {
		t.Error("added model missing")
	}
	if _, ok := tab.Lookup("claude-opus-5-5"); !ok {
		t.Error("built-in prices dropped")
	}
	if len(tab.Prices) != len(Default().Prices)+1 {
		t.Errorf("got %d prices", len(tab.Prices))
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"{\n\"version\": 1,\n\"prices\": [\n{\"model\": \"x\", \"input\": 1,, }]}":                  "line 4",
		`{"version":1,"prices":[{"input":1,"output":2}]}`:                                           `"model" is missing`,
		`{"version":1,"prices":[{"model":"a b","input":1,"output":2}]}`:                             "space",
		`{"version":1,"prices":[{"model":"x","input":-1,"output":2}]}`:                              `"input" must be`,
		`{"version":1,"prices":[{"model":"x","input":1,"output":"2"}]}`:                             `"output" should be a number`,
		`{"version":1,"prices":[{"model":"x","input":1,"output":99999}]}`:                           "looks wrong",
		`{"version":1,"prices":[{"model":"x","input":1,"output":2,"long":{"input":1,"output":2}}]}`: "long_above",
		`{"version":1,"prices":[{"model":"x","inptu":1,"output":2}]}`:                               "inptu",
		`{"version":9,"prices":[]}`:                                                                 "newer Featherlight",
	}
	for in, want := range cases {
		tab, err := Parse([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s): err %v, want %q", in, err, want)
		}
		// Estimates keep working with the built-in prices.
		if _, ok := tab.Lookup("claude-haiku-4-5"); !ok {
			t.Errorf("Parse(%s): built-in prices not returned on error", in)
		}
	}
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, PricesFileName)
	tab, err := LoadFile(p)
	if err != nil || tab.Custom || len(tab.Prices) != len(Default().Prices) {
		t.Fatalf("missing file: %v %v", err, tab.Custom)
	}
	os.WriteFile(p, []byte("  \n"), 0o600)
	if _, err := LoadFile(p); err != nil {
		t.Errorf("empty file: %v", err)
	}
	os.WriteFile(p, []byte(`{"version":1,"prices":[{"model":"claude-x","input":1,"output":1}]}`), 0o600)
	tab, err = LoadFile(p)
	if err != nil || !tab.Custom {
		t.Errorf("custom file: %v", err)
	}
	os.WriteFile(p, []byte(strings.Repeat(" ", maxPricesFile+10)), 0o600)
	if _, err := LoadFile(p); err == nil {
		t.Error("huge file accepted")
	}
}

func TestFormatUSD(t *testing.T) {
	cases := map[float64]string{
		0:          "$0.00",
		0.00001:    "<$0.0001",
		0.000117:   "$0.0001",
		0.0042:     "$0.0042",
		0.012:      "$0.012",
		0.5:        "$0.50",
		0.9949:     "$0.9949",
		0.999:      "$1.00",
		1.234:      "$1.23",
		1234.5:     "$1,234.50",
		-0.5:       "-$0.50",
		math.NaN(): "$?",
	}
	for x, want := range cases {
		if got := FormatUSD(x); got != want {
			t.Errorf("FormatUSD(%v) = %q, want %q", x, got, want)
		}
	}
	rates := map[float64]string{5: "$5", 0.125: "$0.125", 0.5: "$0.50", 18.75: "$18.75", 0.01: "$0.01"}
	for x, want := range rates {
		if got := FormatRate(x); got != want {
			t.Errorf("FormatRate(%v) = %q, want %q", x, got, want)
		}
	}
}

func TestLedger(t *testing.T) {
	l, err := ParseLedger(nil)
	if err != nil {
		t.Fatal(err)
	}
	dec := time.Date(2026, 12, 31, 23, 0, 0, 0, time.Local)
	jan := time.Date(2027, 1, 1, 0, 30, 0, 0, time.Local)
	l.Add(dec, 0.25, true)
	l.Add(dec, 0, false)
	m := l.Add(dec, 0.5, true)
	if !near(m.USD, 0.75) || m.Replies != 3 || m.Unpriced != 1 {
		t.Errorf("december = %+v", m)
	}
	if got := l.Month(jan); got.Replies != 0 {
		t.Errorf("new month not empty: %+v", got)
	}
	l.Add(jan, 1, true)
	back, err := ParseLedger(l.Marshal())
	if err != nil {
		t.Fatal(err)
	}
	if k := back.Keys(); len(k) != 2 || k[0] != "2027-01" || k[1] != "2026-12" {
		t.Errorf("keys = %v", k)
	}
	if !near(back.Month(dec).USD, 0.75) {
		t.Errorf("round trip lost December: %+v", back.Month(dec))
	}
	// Only a year of months is kept.
	for i := 0; i < 20; i++ {
		l.Add(jan.AddDate(0, i, 0), 0.01, true)
	}
	if len(l.Months) != keepMonths {
		t.Errorf("kept %d months", len(l.Months))
	}
	if _, ok := l.Months["2026-12"]; ok {
		t.Error("oldest month not dropped")
	}
}

func TestParseLedgerDamaged(t *testing.T) {
	if _, err := ParseLedger([]byte("{nope")); err == nil {
		t.Error("damaged ledger accepted")
	}
	l, err := ParseLedger([]byte(`{"version":1,"months":{"2026-12":{"usd":1,"replies":2},"garbage":{"usd":5},"2026-11":{"usd":-3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Months) != 1 {
		t.Errorf("bad entries kept: %v", l.Months)
	}
}

func TestCapLevel(t *testing.T) {
	cases := []struct {
		spent, cap float64
		want       int
	}{
		{100, 0, CapNone}, {1, 5, CapNone}, {3.99, 5, CapNone}, {4, 5, CapNear}, {4.99, 5, CapNear}, {5, 5, CapOver}, {7, 5, CapOver},
	}
	for _, c := range cases {
		if got := CapLevel(c.spent, c.cap); got != c.want {
			t.Errorf("CapLevel(%v, %v) = %d, want %d", c.spent, c.cap, got, c.want)
		}
	}
}

func TestCacheSavings(t *testing.T) {
	tab := Default()
	p, ok := tab.Lookup("claude-sonnet-4-6") // $3 in, $3.75 write, $0.30 read
	if !ok {
		t.Fatal("no sonnet 4.6 price")
	}
	// Reading 10,000 tokens saves $2.70 per million; writing 2,000 costs
	// $0.75 per million extra.
	u := api.Usage{InputTokens: 100, OutputTokens: 50, CacheCreationInputTokens: 2000, CacheReadInputTokens: 10000}
	want := (10000*2.70 - 2000*0.75) / 1e6
	if got := p.CacheSavings(u); !near(got, want) {
		t.Errorf("savings = %v, want %v", got, want)
	}
	// Savings + real cost = what it would have cost without caching.
	without := api.Usage{InputTokens: 12100, OutputTokens: 50}
	if got := p.Cost(u) + p.CacheSavings(u); !near(got, p.Cost(without)) {
		t.Errorf("cost %v + savings %v != uncached cost %v", p.Cost(u), p.CacheSavings(u), p.Cost(without))
	}
	// Only writes: negative.
	if got := p.CacheSavings(api.Usage{CacheCreationInputTokens: 1e6}); !near(got, -0.75) {
		t.Errorf("write-only savings = %v", got)
	}
	if got := p.CacheSavings(api.Usage{InputTokens: 500}); got != 0 {
		t.Errorf("no cache, savings = %v", got)
	}
	// Long-prompt prices are used for long prompts (Haiku 5.5).
	h, _ := tab.Lookup("claude-haiku-5-5")
	long := api.Usage{InputTokens: 1, CacheReadInputTokens: 200000}
	if got := h.CacheSavings(long); !near(got, 200000*(h.Long.Input-h.Long.cacheRead())/1e6) {
		t.Errorf("long savings = %v", got)
	}
}
