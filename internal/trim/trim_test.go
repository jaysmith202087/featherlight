package trim

import (
	"strings"
	"testing"
)

func TestEstimate(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", perMessage},
		{"a", 1 + perMessage},
		{"abcdefg", 2 + perMessage},                             // 7 ASCII chars = 2 tokens
		{strings.Repeat("x", 3500), 1000 + perMessage},          // 3.5 chars per token
		{"日本語", 3 + perMessage},                                 // one per character
		{"héllo", 2 + 1 + perMessage},                           // 4 ASCII + 1 accented
		{"\xff\xfe", 2 + perMessage},                            // invalid UTF-8: one per byte
		{"👋 hi", 1 + 1 + perMessage},                            // emoji + 3 ASCII
		{strings.Repeat("word ", 400), 572 + perMessage},        // 2000 chars
		{strings.Repeat("Привет ", 100), 600 + 29 + perMessage}, // Cyrillic overestimated
	}
	for _, c := range cases {
		if got := Estimate(c.in); got != c.want {
			t.Errorf("Estimate(%.20q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// English text should be overestimated (about 4 characters per token in
// reality), never underestimated, before any calibration.
func TestEstimateIsHighForEnglish(t *testing.T) {
	text := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 100)
	real := len(text) / 4
	if got := Estimate(text); got < real {
		t.Errorf("Estimate = %d, below the likely real count %d", got, real)
	}
}

func TestEstimator(t *testing.T) {
	var e Estimator
	if got := e.Scale(1000); got != 1000 {
		t.Fatalf("uncalibrated Scale(1000) = %d", got)
	}
	if e.Ratio() != 1 {
		t.Fatalf("Ratio = %v", e.Ratio())
	}
	e.Calibrate(100, 1000) // too small to trust
	if e.Ratio() != 1 {
		t.Fatalf("small prompt changed the ratio to %v", e.Ratio())
	}
	e.Calibrate(1000, 800)
	if got := e.Scale(1000); got != 800 {
		t.Fatalf("after calibrating to 0.8, Scale(1000) = %d", got)
	}
	e.Calibrate(1000, 600) // averaged with the last reading: 0.7
	if got := e.Scale(1000); got != 700 {
		t.Fatalf("after second reading, Scale(1000) = %d", got)
	}
	var f Estimator
	f.Calibrate(1000, 100000)
	if f.Ratio() != 2 {
		t.Fatalf("ratio not capped at 2: %v", f.Ratio())
	}
	var g Estimator
	g.Calibrate(100000, 10)
	if g.Ratio() != 0.25 {
		t.Fatalf("ratio not floored at 0.25: %v", g.Ratio())
	}
	if got := g.Scale(1); got != 1 {
		t.Fatalf("Scale(1) rounded to %d", got)
	}
	if got := g.Tokens("abcdefg"); got != 2 { // (2+4)*0.25 = 1.5 -> 2
		t.Fatalf("Tokens = %d", got)
	}
	var nilE *Estimator
	if nilE.Scale(5) != 5 || nilE.Ratio() != 1 {
		t.Fatal("nil Estimator should pass numbers through")
	}
	nilE.Calibrate(1000, 1000) // must not panic
}

func sum(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

func TestFitUnderBudget(t *testing.T) {
	sizes := []int{100, 200, 100}
	p := Fit(sizes, 50, 0, 1000)
	if p.From != 0 || p.Tokens != 450 || p.Total != 450 || p.Trimmed || p.Over {
		t.Fatalf("got %+v", p)
	}
}

func TestFitNoBudget(t *testing.T) {
	sizes := []int{5000, 5000, 5000}
	p := Fit(sizes, 0, 2, 0)
	if p.From != 0 || p.Tokens != 15000 || p.Trimmed {
		t.Fatalf("no budget should send everything from the start: %+v", p)
	}
	if p := Fit(nil, 10, 0, 100); p.From != 0 || p.Tokens != 10 {
		t.Fatalf("empty: %+v", p)
	}
}

func TestFitTrimsToTarget(t *testing.T) {
	// Ten exchanges of 100 + 100 tokens, then a new 100-token message.
	var sizes []int
	for i := 0; i < 10; i++ {
		sizes = append(sizes, 100, 100)
	}
	sizes = append(sizes, 100)
	// 2100 tokens with a budget of 2000: trim to 1500 or less.
	p := Fit(sizes, 0, 0, 2000)
	if !p.Trimmed || p.Over {
		t.Fatalf("want a trim: %+v", p)
	}
	if p.From%2 != 0 {
		t.Fatalf("From %d is not a user message", p.From)
	}
	if p.Tokens > Target(2000) || p.Tokens != sum(sizes[p.From:]) {
		t.Fatalf("Tokens %d (from %d) not at or under the target %d", p.Tokens, p.From, Target(2000))
	}
	if p.From != 6 { // 2100 - 3*200 = 1500
		t.Fatalf("From = %d, want 6", p.From)
	}

	// The next turns fit without moving From again (cache stays valid)...
	sizes = append(sizes, 100, 100)
	q := Fit(sizes, 0, p.From, 2000)
	if q.From != p.From || q.Trimmed {
		t.Fatalf("From moved again too soon: %+v", q)
	}
	// ...until the budget is passed again.
	for i := 0; i < 3; i++ {
		sizes = append(sizes, 100, 100)
	}
	r := Fit(sizes, 0, q.From, 2000)
	if !r.Trimmed || r.From <= q.From || r.Tokens > Target(2000) {
		t.Fatalf("second trim: %+v", r)
	}
}

func TestFitSystemCounts(t *testing.T) {
	sizes := []int{100, 100, 100}
	p := Fit(sizes, 1950, 0, 2000)
	// Even the newest message alone with the instructions is over.
	if p.From != 2 || !p.Over || !p.Trimmed || p.Tokens != 2050 {
		t.Fatalf("got %+v", p)
	}
}

func TestFitHugeNewMessage(t *testing.T) {
	sizes := []int{100, 100, 50000}
	p := Fit(sizes, 0, 0, 2000)
	if p.From != 2 || !p.Over {
		t.Fatalf("got %+v", p)
	}
	// Only one message: nothing to trim, but Over.
	p = Fit([]int{50000}, 0, 0, 2000)
	if p.From != 0 || !p.Over || p.Trimmed {
		t.Fatalf("single message: %+v", p)
	}
}

func TestFitClampsFrom(t *testing.T) {
	sizes := []int{10, 10, 10}
	for _, from := range []int{-3, 1, 7, 100} {
		p := Fit(sizes, 0, from, 1000)
		if p.From%2 != 0 || p.From < 0 || p.From > 2 {
			t.Errorf("from %d gave From %d", from, p.From)
		}
		if p.Tokens != sum(sizes[p.From:]) {
			t.Errorf("from %d: Tokens %d", from, p.Tokens)
		}
	}
	// A conversation shorter than the old From (an exchange failed and
	// was dropped): start at the newest message.
	p := Fit([]int{10}, 0, 4, 1000)
	if p.From != 0 {
		t.Fatalf("From = %d", p.From)
	}
}

// Property: whatever the sizes, From is a user message, never past the
// newest one, and Tokens matches what is sent.
func TestFitProperties(t *testing.T) {
	seed := uint32(7)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>8) % n
	}
	for round := 0; round < 2000; round++ {
		n := 1 + 2*next(30)
		sizes := make([]int, n)
		for i := range sizes {
			sizes[i] = 1 + next(3000)
		}
		system := next(500)
		budget := MinBudget + next(20000)
		from := next(n + 3)
		p := Fit(sizes, system, from, budget)
		if p.From%2 != 0 || p.From > n-1 || p.From < 0 {
			t.Fatalf("round %d: From %d of %d", round, p.From, n)
		}
		if p.Tokens != system+sum(sizes[p.From:]) {
			t.Fatalf("round %d: Tokens %d != %d", round, p.Tokens, system+sum(sizes[p.From:]))
		}
		if p.Total != system+sum(sizes) {
			t.Fatalf("round %d: Total wrong", round)
		}
		if !p.Over && p.Tokens > budget {
			t.Fatalf("round %d: over budget without Over: %+v", round, p)
		}
		if p.Trimmed && !p.Over && p.Tokens > Target(budget) && p.From < n-1 {
			t.Fatalf("round %d: trimmed but stopped above target: %+v", round, p)
		}
	}
}
