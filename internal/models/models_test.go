package models

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
)

func day(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// sample mirrors internal/api/testdata/models_list.json.
func sample() []api.ModelInfo {
	return []api.ModelInfo{
		{ID: "claude-sonnet-4-5-20250929", DisplayName: "Claude Sonnet 4.5", CreatedAt: day(2025, 9, 29)},
		{ID: "claude-3-5-haiku-20241022", DisplayName: "Claude Haiku 3.5", CreatedAt: day(2024, 10, 22)},
		{ID: "claude-opus-4-5-20251101", DisplayName: "Claude Opus 4.5", CreatedAt: day(2025, 11, 24)},
		{ID: "claude-haiku-4-5-20251001", DisplayName: "Claude Haiku 4.5", CreatedAt: day(2025, 10, 15)},
		{ID: "claude-opus-4-1-20250805", DisplayName: "Claude Opus 4.1", CreatedAt: day(2025, 8, 5)},
	}
}

func ids(ms []api.ModelInfo) string {
	var s []string
	for _, m := range ms {
		s = append(s, m.ID)
	}
	return strings.Join(s, ",")
}

func TestTierOf(t *testing.T) {
	cases := map[string]Tier{
		"claude-haiku-4-5":           TierFast,
		"claude-3-5-haiku-20241022":  TierFast,
		"claude-sonnet-4-5-20250929": TierBalanced,
		"CLAUDE-OPUS-4-5":            TierCapable,
		"claude-mythos-5":            TierCapable,
		"claude-instant-1":           TierOther,
	}
	for id, want := range cases {
		if got := TierOf(id); got != want {
			t.Errorf("TierOf(%q) = %v, want %v", id, got, want)
		}
	}
	if TierFast.Label() == "" || TierOther.Label() != "" {
		t.Error("labels")
	}
}

func TestSorted(t *testing.T) {
	in := sample()
	got := ids(Sorted(in))
	want := "claude-opus-4-5-20251101,claude-haiku-4-5-20251001,claude-sonnet-4-5-20250929,claude-opus-4-1-20250805,claude-3-5-haiku-20241022"
	if got != want {
		t.Errorf("Sorted = %s", got)
	}
	if ids(in) == want {
		t.Error("Sorted changed its input")
	}
	// Undated models (built-in list) keep their order, after dated ones.
	mixed := []api.ModelInfo{{ID: "b"}, {ID: "a"}, {ID: "dated", CreatedAt: day(2020, 1, 1)}}
	if got := ids(Sorted(mixed)); got != "dated,b,a" {
		t.Errorf("mixed = %s", got)
	}
	// Same date: by ID.
	same := []api.ModelInfo{{ID: "z", CreatedAt: day(2025, 1, 1)}, {ID: "y", CreatedAt: day(2025, 1, 1)}}
	if got := ids(Sorted(same)); got != "y,z" {
		t.Errorf("same date = %s", got)
	}
}

func TestDefault(t *testing.T) {
	if got := Default(sample()); got != "claude-haiku-4-5-20251001" {
		t.Errorf("Default = %s (want the newest Haiku)", got)
	}
	noHaiku := []api.ModelInfo{
		{ID: "claude-opus-4-5", CreatedAt: day(2025, 11, 1)},
		{ID: "claude-sonnet-4", CreatedAt: day(2025, 5, 1)},
		{ID: "claude-sonnet-4-5", CreatedAt: day(2025, 9, 1)},
	}
	if got := Default(noHaiku); got != "claude-sonnet-4-5" {
		t.Errorf("no haiku: %s", got)
	}
	odd := []api.ModelInfo{{ID: "x-1", CreatedAt: day(2025, 1, 1)}, {ID: "x-2", CreatedAt: day(2026, 1, 1)}}
	if got := Default(odd); got != "x-2" {
		t.Errorf("unknown families: %s", got)
	}
	if Default(nil) != FallbackDefault {
		t.Error("empty list should give the fallback")
	}
	var nilCat *Catalog
	if nilCat.Default() != FallbackDefault || BuiltIn().Default() != FallbackDefault {
		t.Error("built-in default")
	}
}

func TestResolve(t *testing.T) {
	c := &Catalog{Models: sample()}
	if got := Resolve("  claude-opus-4-1-20250805 ", c); got != "claude-opus-4-1-20250805" {
		t.Errorf("chosen: %s", got)
	}
	if got := Resolve("", c); got != "claude-haiku-4-5-20251001" {
		t.Errorf("default: %s", got)
	}
	if got := Resolve("", nil); got != FallbackDefault {
		t.Errorf("nil catalog: %s", got)
	}
}

func TestMatch(t *testing.T) {
	c := &Catalog{Models: sample()}
	cases := map[string]string{
		"1":                          "claude-opus-4-5-20251101",
		"5":                          "claude-3-5-haiku-20241022",
		"claude-sonnet-4-5-20250929": "claude-sonnet-4-5-20250929",
		"CLAUDE-SONNET-4-5-20250929": "claude-sonnet-4-5-20250929",
		"Claude Opus 4.1":            "claude-opus-4-1-20250805",
		"opus 4.1":                   "claude-opus-4-1-20250805",
		"haiku":                      "claude-haiku-4-5-20251001",
		"Opus":                       "claude-opus-4-5-20251101",
		"claude sonnet":              "claude-sonnet-4-5-20250929",
		"sonnet-4-5":                 "claude-sonnet-4-5-20250929",
		"3-5":                        "claude-3-5-haiku-20241022",
	}
	for q, want := range cases {
		m, err := c.Match(q)
		if err != nil || m.ID != want {
			t.Errorf("Match(%q) = %q, %v; want %q", q, m.ID, err, want)
		}
	}
	for _, q := range []string{"", "  ", "0", "6", "-1", "gpt-4", "llama"} {
		if _, err := c.Match(q); err == nil {
			t.Errorf("Match(%q) should fail", q)
		}
	}
	_, err := c.Match("4-5")
	var me *MatchError
	if !errors.As(err, &me) || len(me.Candidates) != 3 || !strings.Contains(err.Error(), "more than one") {
		t.Errorf("ambiguous: %v", err)
	}
	var nilCat *Catalog
	if _, err := nilCat.Match("1"); err == nil {
		t.Error("nil catalog")
	}
}

func TestFind(t *testing.T) {
	c := &Catalog{Models: sample()}
	if m, ok := c.Find("claude-opus-4-1-20250805"); !ok || m.Name() != "Claude Opus 4.1" {
		t.Error("Find existing")
	}
	if _, ok := c.Find("claude-opus"); ok {
		t.Error("Find must be exact")
	}
}

func TestFresh(t *testing.T) {
	now := day(2026, 12, 18)
	mk := func(at time.Time) *Catalog { return &Catalog{FetchedAt: at, Models: sample()} }
	cases := []struct {
		c    *Catalog
		want bool
	}{
		{nil, false},
		{mk(time.Time{}), false},
		{&Catalog{FetchedAt: now}, false}, // no models
		{mk(now), true},
		{mk(now.Add(-6 * 24 * time.Hour)), true},
		{mk(now.Add(-CacheTTL)), false},
		{mk(now.Add(30 * time.Minute)), true},      // clock a little ahead
		{mk(now.Add(400 * 24 * time.Hour)), false}, // clock badly wrong
	}
	for i, tc := range cases {
		if got := tc.c.Fresh(now); got != tc.want {
			t.Errorf("case %d: Fresh = %v", i, got)
		}
	}
}

func newStore(t *testing.T) *config.Store {
	return &config.Store{Dir: filepath.Join(t.TempDir(), "fl")}
}

func TestCacheRoundTrip(t *testing.T) {
	s := newStore(t)
	if c, err := LoadCache(s); c != nil || err != nil {
		t.Fatalf("missing cache: %v, %v", c, err)
	}
	at := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	if err := SaveCache(s, &Catalog{FetchedAt: at, Models: sample(), Source: SourceAPI}); err != nil {
		t.Fatal(err)
	}
	c, err := LoadCache(s)
	if err != nil || c == nil {
		t.Fatalf("load: %v", err)
	}
	if !c.FetchedAt.Equal(at) || ids(c.Models) != ids(sample()) || c.Source != SourceCache {
		t.Errorf("round trip: %+v", c)
	}
	if !c.Models[0].CreatedAt.Equal(day(2025, 9, 29)) {
		t.Error("created_at lost")
	}
}

func TestCacheIgnoresBadFiles(t *testing.T) {
	for name, body := range map[string]string{
		"damaged":     "{not json",
		"old version": `{"version": 99, "fetched_at": "2026-12-18T00:00:00Z", "models": [{"id": "x"}]}`,
		"empty":       `{"version": 1, "models": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			os.MkdirAll(s.Dir, 0o700)
			os.WriteFile(filepath.Join(s.Dir, CacheFile), []byte(body), 0o600)
			if c, err := LoadCache(s); c != nil || err != nil {
				t.Errorf("got %v, %v", c, err)
			}
		})
	}
}

type fakeLister struct {
	models []api.ModelInfo
	err    error
	calls  int
}

func (f *fakeLister) ListModels(ctx context.Context) ([]api.ModelInfo, error) {
	f.calls++
	return f.models, f.err
}

func TestGetFetchesAndCaches(t *testing.T) {
	s := newStore(t)
	now := day(2026, 12, 18)
	f := &fakeLister{models: sample()}
	c, err := Get(context.Background(), s, f, false, now)
	if err != nil || c.Source != SourceAPI || f.calls != 1 {
		t.Fatalf("first: %v, %v, calls %d", c, err, f.calls)
	}
	// Second run within the TTL: no network.
	c, err = Get(context.Background(), s, f, false, now.Add(24*time.Hour))
	if err != nil || c.Source != SourceCache || f.calls != 1 {
		t.Fatalf("cached: %v, %v, calls %d", c.Source, err, f.calls)
	}
	// Refresh forces a fetch.
	if c, _ = Get(context.Background(), s, f, true, now); c.Source != SourceAPI || f.calls != 2 {
		t.Fatalf("refresh: %v, calls %d", c.Source, f.calls)
	}
	// After the TTL it fetches again.
	if _, _ = Get(context.Background(), s, f, false, now.Add(CacheTTL+time.Hour)); f.calls != 3 {
		t.Fatalf("expired: calls %d", f.calls)
	}
}

func TestGetFallbacks(t *testing.T) {
	now := day(2026, 12, 18)
	offline := &api.NetworkError{Op: "connecting to the API", Err: errors.New("no route to host")}

	t.Run("no key, no cache", func(t *testing.T) {
		c, err := Get(context.Background(), newStore(t), nil, false, now)
		if !errors.Is(err, api.ErrNoAPIKey) || c.Source != SourceBuiltIn || c.Default() != FallbackDefault {
			t.Fatalf("%v, %v", c.Source, err)
		}
	})
	t.Run("offline, no cache", func(t *testing.T) {
		c, err := Get(context.Background(), newStore(t), &fakeLister{err: offline}, false, now)
		if err != offline || c.Source != SourceBuiltIn {
			t.Fatalf("%v, %v", c.Source, err)
		}
	})
	t.Run("offline, stale cache", func(t *testing.T) {
		s := newStore(t)
		SaveCache(s, &Catalog{FetchedAt: now.Add(-30 * 24 * time.Hour), Models: sample()})
		c, err := Get(context.Background(), s, &fakeLister{err: offline}, false, now)
		if err != offline || c.Source != SourceStale || len(c.Models) != 5 {
			t.Fatalf("%v, %v", c.Source, err)
		}
	})
	t.Run("refresh fails, fresh cache", func(t *testing.T) {
		s := newStore(t)
		SaveCache(s, &Catalog{FetchedAt: now, Models: sample()})
		c, err := Get(context.Background(), s, &fakeLister{err: offline}, true, now)
		if err != offline || c.Source != SourceCache {
			t.Fatalf("%v, %v", c.Source, err)
		}
	})
	t.Run("empty list from API", func(t *testing.T) {
		s := newStore(t)
		SaveCache(s, &Catalog{FetchedAt: now.Add(-30 * 24 * time.Hour), Models: sample()})
		c, err := Get(context.Background(), s, &fakeLister{}, false, now)
		if err == nil || c.Source != SourceStale {
			t.Fatalf("%v, %v", c.Source, err)
		}
		if c2, _ := LoadCache(s); c2 == nil || len(c2.Models) != 5 {
			t.Error("empty reply must not overwrite the cache")
		}
	})
}

func TestGetCacheNotSaved(t *testing.T) {
	// The settings "folder" is a file, so the cache can't be written.
	p := filepath.Join(t.TempDir(), "file")
	os.WriteFile(p, []byte("x"), 0o600)
	s := &config.Store{Dir: p}
	c, err := Get(context.Background(), s, &fakeLister{models: sample()}, false, day(2026, 12, 18))
	var ce *CacheError
	if !errors.As(err, &ce) || c.Source != SourceAPI || len(c.Models) != 5 {
		t.Fatalf("%v, %v", c, err)
	}
}

func TestSourceString(t *testing.T) {
	for _, s := range []Source{SourceBuiltIn, SourceCache, SourceStale, SourceAPI} {
		if s.String() == "" {
			t.Errorf("%d has no name", s)
		}
	}
}
