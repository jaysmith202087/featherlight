package web

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// pageBudget is the promise in PLAN.md: everything a browser loads to show
// the page, apart from the conversation itself, in well under 30 KB.
const pageBudget = 30 << 10

func TestStyleIsServed(t *testing.T) {
	s := newServer(t, Status{KeySet: true})
	link := regexp.MustCompile(`<link rel="stylesheet" type="text/css" href="([^"]+)">`)
	// The page asking for the code is styled too, so no cookie is needed.
	for _, page := range []string{s.testGet(), send(s, "GET", "/", "").Body.String()} {
		m := link.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no stylesheet link:\n%s", page)
		}
		w := send(s, "GET", m[1], "")
		if w.Code != 200 || w.Body.String() != string(styleCSS) || w.Header().Get("Content-Type") != "text/css; charset=utf-8" {
			t.Errorf("%s: status %d, type %q, %d bytes", m[1], w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age=31536000") {
			t.Errorf("the page reloads every 3 s, but the stylesheet has Cache-Control %q", cc)
		}
	}
	// Under any other address a browser mustn't keep it: it could be stale.
	for _, u := range []string{"/style.css", "/style.css?v=old"} {
		if w := send(s, "GET", u, ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: status %d, Cache-Control %q", u, w.Code, w.Header().Get("Cache-Control"))
		}
	}
	// It is behind the same checks as everything else, except signing in.
	if w := send(s, "GET", styleURL(), "", "Host", "evil.example"); w.Code != 403 {
		t.Errorf("for another host: status %d", w.Code)
	}
	if w := send(s, "POST", styleURL(), "csrf="+s.csrf, "Cookie", s.testCookie()); w.Code == 200 {
		t.Error("answers a POST")
	}
}

func TestPageSizeBudget(t *testing.T) {
	// The frame of the page at its fullest, and a chat of 200 messages.
	f := &fakeChat{view: View{CanSave: true, OverCap: true, Draft: "x", Problem: "p", Notes: []string{"n"}}}
	s := chatServer(t, f)
	frame := len(s.testGet())
	for i := 0; i < 200; i++ {
		f.view.Messages = append(f.view.Messages, Message{i%2 == 0, "message " + strconv.Itoa(i)})
	}
	long := len(s.testGet())
	t.Logf("stylesheet %d bytes, page frame %d, with 200 short messages %d", len(styleCSS), frame, long)
	if n := len(styleCSS) + frame; n > pageBudget/3 {
		t.Errorf("stylesheet and empty page take %d bytes; keep room for Days 21-29", n)
	}
	if n := len(styleCSS) + long; n > pageBudget {
		t.Errorf("stylesheet and a 200-message page take %d bytes, over %d", n, pageBudget)
	}
}

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// Old browsers drop a rule or the whole block when they meet something they
// don't know, and nothing may be fetched from elsewhere.
func TestStyleSuitsOldBrowsers(t *testing.T) {
	css := cssComment.ReplaceAllString(string(styleCSS), "")
	for _, bad := range []string{"url(", "@import", "@font-face", "@supports", "var(", "calc(", "--",
		"flex", "grid", "rgba(", "hsl", "sticky", "gap:", ":not(", ":is(", ":has(", "outline: none", "outline: 0", "!important"} {
		if strings.Contains(css, bad) {
			t.Errorf("uses %q", bad)
		}
	}
	if m := regexp.MustCompile(`[0-9](rem|vh|vw)\b`).FindString(css); m != "" {
		t.Errorf("uses the unit %q", m)
	}
	for i := 0; i < len(css); i++ {
		if css[i] >= 0x80 {
			t.Fatal("not plain ASCII")
		}
	}
	// IE 8 skips @media (...) blocks, so they must come last.
	if i := strings.Index(css, "@media"); i < 0 || strings.Contains(regexp.MustCompile(`(?s)@media[^{]*\{([^{}]*\{[^}]*\}\s*)*\}`).ReplaceAllString(css[i:], ""), "{") {
		t.Error("a base rule comes after the @media blocks")
	}
	if strings.Count(css, "{") != strings.Count(css, "}") {
		t.Error("unbalanced braces")
	}
}

// Every class and id in the stylesheet is used by a page, and the other way
// round, so neither collects leftovers.
func TestStyleMatchesPages(t *testing.T) {
	var html strings.Builder
	for _, tm := range pages.Templates() {
		if tm.Tree != nil {
			html.WriteString(tm.Tree.Root.String())
		}
	}
	css := cssComment.ReplaceAllString(string(styleCSS), "")
	css = regexp.MustCompile(`\{[^{}]*\}`).ReplaceAllString(css, "{}") // selectors only
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(html.String(), -1) {
		for _, c := range strings.Fields(regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(m[1], " ")) {
			used["."+c] = true
		}
	}
	styled := map[string]bool{}
	for _, c := range regexp.MustCompile(`\.[a-z][a-z-]*`).FindAllString(css, -1) {
		styled[c] = true
		if !used[c] {
			t.Errorf("%s is styled but no page uses it", c)
		}
	}
	for c := range used {
		if !styled[c] {
			t.Errorf("%s is used but not styled", c)
		}
	}
	for _, id := range regexp.MustCompile(`#([a-z]+)`).FindAllStringSubmatch(css, -1) {
		if !strings.Contains(html.String(), `id="`+id[1]+`"`) {
			t.Errorf("#%s is styled but no page has it", id[1])
		}
	}
}

// Text needs a contrast of 4.5 to be readable on a faded old screen (and for
// WCAG AA). Rules without a background of their own are checked against
// every background they can appear on.
func TestStyleContrast(t *testing.T) {
	css := cssComment.ReplaceAllString(string(styleCSS), "")
	prop := func(body, name string) string {
		m := regexp.MustCompile(`(?:^|[;\s])` + name + `:\s*(#[0-9a-f]{6})`).FindStringSubmatch(body)
		if m == nil {
			return ""
		}
		return m[1]
	}
	n := 0
	for _, m := range regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1) {
		sel, fg := strings.TrimSpace(m[1]), prop(m[2], "color")
		if fg == "" || sel == "hr" {
			continue
		}
		bgs := []string{"#f3f4f6", "#ffffff", "#e6effa"} // page, Claude, you
		if bg := prop(m[2], "background"); bg != "" {
			bgs = []string{bg}
		}
		for _, bg := range bgs {
			n++
			if c := contrast(t, fg, bg); c < 4.5 {
				t.Errorf("%s: %s on %s has contrast %.2f", sel, fg, bg, c)
			}
		}
	}
	if n < 15 {
		t.Errorf("checked only %d pairs", n)
	}
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	lum := func(hex string) float64 {
		v, err := strconv.ParseUint(hex[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		sum := 0.0
		for i, k := range []float64{0.0722, 0.7152, 0.2126} {
			c := float64(v>>(8*uint(i))&0xff) / 255
			if c <= 0.03928 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			sum += k * c
		}
		return sum
	}
	x, y := lum(a), lum(b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}
