package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
)

// costCmd runs "featherlight cost args...".
func (s *setupEnv) costCmd(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := RunEnv(Env{
		Args:   append([]string{"cost"}, args...),
		Stdin:  strings.NewReader(""),
		Stdout: &out, Stderr: &errb,
		Getenv:    func(k string) string { return s.env[k] },
		NewClient: s.api.client,
		Now:       func() time.Time { return testNow },
	})
	return code, out.String(), errb.String()
}

func (s *setupEnv) store(t *testing.T) *config.Store {
	t.Helper()
	st, err := config.Open(func(k string) string { return s.env[k] })
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// setCap saves a spending cap directly (the command rounds to cents; the
// tests need tiny caps to match the fixtures' tiny costs).
func (s *setupEnv) setCap(t *testing.T, usd float64) {
	t.Helper()
	st := s.store(t)
	cfg, _ := st.Load()
	cfg.SpendingCap = usd
	if err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func (s *setupEnv) ledger(t *testing.T) cost.Ledger {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, cost.SpendingFileName))
	if err != nil {
		t.Fatal(err)
	}
	l, err := cost.ParseLedger(b)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// One stream_ok.sse reply on Haiku 4.5: 12 in, 21 out = $0.000117.
const fixtureCost = (12*1 + 21*5) / 1e6

func TestChatCostLineAfterEachReply(t *testing.T) {
	s := newAskEnv(t)
	_, _, errOut := s.chat(true, "Hi\r"+keyCtrlD)
	if !strings.Contains(errOut, "(12 in, 21 out, about $0.0001)") {
		t.Errorf("no cost line:\n%s", errOut)
	}
	// Piped chats keep stderr quiet.
	_, _, errOut = s.chat(false, "Hi\n")
	if strings.Contains(errOut, " in, ") {
		t.Errorf("cost line in piped chat:\n%s", errOut)
	}
	// It can be turned off.
	if code, out, _ := s.costCmd("--line", "off"); code != ExitOK || !strings.Contains(out, "no longer show") {
		t.Fatalf("--line off: %d %s", code, out)
	}
	_, _, errOut = s.chat(true, "Hi\r"+keyCtrlD)
	if strings.Contains(errOut, " in, ") {
		t.Errorf("cost line shown after --line off:\n%s", errOut)
	}
	_, out, _ := s.run("", "--show")
	if !strings.Contains(out, "Cost line:       off") {
		t.Errorf("setup --show:\n%s", out)
	}
}

func TestSpendingIsRecordedPerMonth(t *testing.T) {
	s := newAskEnv(t)
	s.chat(false, "Hi\nAgain\n")
	if code, _, errOut := s.ask("", "Hello"); code != ExitOK {
		t.Fatalf("ask: %s", errOut)
	}
	m := s.ledger(t).Month(testNow)
	if m.Replies != 3 || m.Unpriced != 0 || m.USD < 3*fixtureCost*0.999 || m.USD > 3*fixtureCost*1.001 {
		t.Errorf("month = %+v, want 3 replies, $%v", m, 3*fixtureCost)
	}
	// The file holds totals only: no messages, models or key.
	b, _ := os.ReadFile(filepath.Join(s.dir, cost.SpendingFileName))
	for _, bad := range []string{"Hi", "haiku", askKey} {
		if strings.Contains(string(b), bad) {
			t.Errorf("spending.json contains %q:\n%s", bad, b)
		}
	}
	code, out, _ := s.costCmd()
	if code != ExitOK || !strings.Contains(out, "this month (December 2026): $0.0004 over 3 replies") {
		t.Errorf("cost summary:\n%s", out)
	}
	if !strings.Contains(out, "Monthly spending cap: none") || !strings.Contains(out, "built-in list from "+cost.DefaultsDate) {
		t.Errorf("cost summary:\n%s", out)
	}
}

func TestAskUsageShowsCost(t *testing.T) {
	s := newAskEnv(t)
	_, _, errOut := s.ask("", "--usage", "Hello")
	if !strings.Contains(errOut, "Tokens: 12 in, 21 out. Estimated cost: $0.0001.") {
		t.Errorf("ask --usage:\n%s", errOut)
	}
}

func TestUnpricedModel(t *testing.T) {
	s := newAskEnv(t)
	s.api.stream = "stream_unpriced.sse"
	_, out, errOut := s.chat(true, "Hi\r/cost\r"+keyCtrlD)
	if !strings.Contains(errOut, "(12 in, 21 out)") {
		t.Errorf("unpriced reply line:\n%s", errOut)
	}
	if !strings.Contains(out, "estimated cost:    unknown") {
		t.Errorf("/cost:\n%s", out)
	}
	m := s.ledger(t).Month(testNow)
	if m.Replies != 1 || m.Unpriced != 1 || m.USD != 0 {
		t.Errorf("month = %+v", m)
	}
	_, out, _ = s.costCmd()
	if !strings.Contains(out, "plus 1 reply from models with no price") {
		t.Errorf("summary:\n%s", out)
	}
	// Adding a price in prices.json makes it priced.
	os.WriteFile(filepath.Join(s.dir, cost.PricesFileName),
		[]byte(`{"version":1,"prices":[{"model":"claude-future-9","name":"Future","input":1,"output":5}]}`), 0o600)
	_, _, errOut = s.chat(true, "Hi\r"+keyCtrlD)
	if !strings.Contains(errOut, "(12 in, 21 out, about $0.0001)") {
		t.Errorf("after adding a price:\n%s", errOut)
	}
}

func TestCapWarnings(t *testing.T) {
	s := newAskEnv(t)
	// 1 reply = 84% of this cap; 2 replies are over it.
	s.setCap(t, fixtureCost/0.84)
	_, _, errOut := s.chat(false, "Hi\nAgain\nThird\n")
	if strings.Count(errOut, "Heads-up") != 1 || !strings.Contains(errOut, "(84%)") {
		t.Errorf("near-cap warning:\n%s", errOut)
	}
	if strings.Count(errOut, "Spending cap reached") != 1 {
		t.Errorf("over-cap warning should show once:\n%s", errOut)
	}
	// Piped chats aren't held: all three were sent.
	if n := s.ledger(t).Month(testNow).Replies; n != 3 {
		t.Errorf("replies = %d", n)
	}
	// ask warns before sending, and still sends.
	code, out, errOut := s.ask("", "Hello")
	if code != ExitOK || !strings.Contains(errOut, "Spending cap reached") || out == "" {
		t.Errorf("ask over cap: %d %q %q", code, out, errOut)
	}
	_, out, _ = s.run("", "--show")
	if !strings.Contains(out, "Spending cap:") || strings.Contains(out, "Spending cap:    none") {
		t.Errorf("setup --show:\n%s", out)
	}
}

func TestChatHoldsMessageOverCap(t *testing.T) {
	s := newAskEnv(t)
	s.chat(false, "Hi\n") // spend something this month
	s.setCap(t, fixtureCost/2)
	before := len(s.api.bodies)
	// Typed once: held. Sent again (Up, Enter): goes. Then no more asking.
	_, out, errOut := s.chat(true, "Over\r"+keyUp+"\r"+"Next\r"+keyCtrlD)
	if !strings.Contains(errOut, "Spending cap reached") {
		t.Errorf("no warning at start:\n%s", errOut)
	}
	if strings.Count(out, "Your monthly spending cap") != 1 || !strings.Contains(out, "Press Up and Enter") {
		t.Errorf("hold message:\n%s", out)
	}
	if got := len(s.api.bodies) - before; got != 2 {
		t.Errorf("sent %d messages, want 2 (Over after confirming, Next)", got)
	}
}

func TestCostCommandCapAndReset(t *testing.T) {
	s := newAskEnv(t)
	for _, bad := range []string{"-1", "abc", "1e9", "NaN"} {
		if code, _, _ := s.costCmd("--cap", bad); code != ExitUsage {
			t.Errorf("--cap %s: code %d", bad, code)
		}
	}
	code, out, _ := s.costCmd("--cap", "$12.345")
	if code != ExitOK || !strings.Contains(out, "Monthly spending cap: $12.35") {
		t.Fatalf("--cap: %d %s", code, out)
	}
	cfg, _ := s.store(t).Load()
	if cfg.SpendingCap != 12.35 {
		t.Errorf("saved cap %v", cfg.SpendingCap)
	}
	b, _ := os.ReadFile(s.store(t).ConfigPath())
	var raw map[string]interface{}
	json.Unmarshal(b, &raw)
	if raw["spending_cap_usd"] != 12.35 {
		t.Errorf("config.json: %s", b)
	}
	_, out, _ = s.costCmd()
	if !strings.Contains(out, "Monthly spending cap: $12.35 (0% used)") {
		t.Errorf("summary:\n%s", out)
	}
	s.chat(false, "Hi\n")
	if code, out, _ := s.costCmd("--reset"); code != ExitOK || !strings.Contains(out, "back to zero") {
		t.Errorf("--reset: %s", out)
	}
	if m := s.ledger(t).Month(testNow); m.Replies != 0 {
		t.Errorf("after reset: %+v", m)
	}
	if code, out, _ := s.costCmd("--cap", "off"); code != ExitOK || !strings.Contains(out, "No monthly spending cap") {
		t.Errorf("--cap off: %s", out)
	}
	if code, _, _ := s.costCmd("--cap", "5", "--reset"); code != ExitUsage {
		t.Errorf("two options: %d", code)
	}
	if code, _, _ := s.costCmd("extra"); code != ExitUsage {
		t.Errorf("extra arg: %d", code)
	}
}

func TestCostPricesAndEdit(t *testing.T) {
	s := newAskEnv(t)
	code, out, _ := s.costCmd("--prices")
	if code != ExitOK || !strings.Contains(out, "Claude Haiku 4.5") || !strings.Contains(out, "over 100k prompt") {
		t.Errorf("--prices:\n%s", out)
	}
	code, out, _ = s.costCmd("--edit-prices")
	path := filepath.Join(s.dir, cost.PricesFileName)
	if code != ExitOK || !strings.Contains(out, "Created "+path) {
		t.Fatalf("--edit-prices: %d %s", code, out)
	}
	if _, err := cost.LoadFile(path); err != nil {
		t.Fatalf("template doesn't load: %v", err)
	}
	// Second time: just says where it is.
	if _, out, _ = s.costCmd("--edit-prices"); !strings.Contains(out, "Your price list is") {
		t.Errorf("second --edit-prices:\n%s", out)
	}
	// A hand edit gone wrong is reported with a line number; estimates go
	// on with the built-in prices.
	os.WriteFile(path, []byte("{\n  \"version\": 1,\n  \"prices\": [ oops ]\n}\n"), 0o600)
	code, _, errOut := s.costCmd("--edit-prices")
	if code != ExitError || !strings.Contains(errOut, "line 3") {
		t.Errorf("broken file: %d %s", code, errOut)
	}
	_, _, errOut = s.costCmd("--prices")
	if !strings.Contains(errOut, "Using the built-in prices") {
		t.Errorf("--prices with broken file:\n%s", errOut)
	}
	_, _, errOut = s.chat(true, "Hi\r"+keyCtrlD)
	if !strings.Contains(errOut, "about $0.0001") {
		t.Errorf("chat with broken prices.json:\n%s", errOut)
	}
}

func TestDamagedSpendingFileIsReplaced(t *testing.T) {
	s := newAskEnv(t)
	os.MkdirAll(s.dir, 0o700)
	os.WriteFile(filepath.Join(s.dir, cost.SpendingFileName), []byte("{not json"), 0o600)
	code, _, errOut := s.chat(false, "Hi\nAgain\n")
	if code != ExitOK {
		t.Fatalf("chat failed: %s", errOut)
	}
	if strings.Count(errOut, "spending record is damaged") != 1 {
		t.Errorf("damage should be reported once:\n%s", errOut)
	}
	if m := s.ledger(t).Month(testNow); m.Replies != 2 {
		t.Errorf("month after repair = %+v", m)
	}
}

func TestParseCap(t *testing.T) {
	ok := map[string]float64{"5": 5, "$5": 5, " 12.50 ": 12.5, "1,000": 1000, "off": 0, "none": 0, "0": 0, "0.004": 0}
	for in, want := range ok {
		if got, err := parseCap(in); err != nil || got != want {
			t.Errorf("parseCap(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "-2", "five", "Inf", "200000"} {
		if _, err := parseCap(in); err == nil {
			t.Errorf("parseCap(%q) accepted", in)
		}
	}
}
