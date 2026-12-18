// Package models keeps the list of Claude models a user can pick from: it
// fetches the list from the API, caches it in the settings folder so most
// runs need no network call, and chooses a sensible default (the newest
// fast, low-cost model) when the user hasn't picked one.
package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
)

// CacheFile is the model cache's name inside the settings folder.
const CacheFile = "models.json"

// CacheTTL is how long a fetched list is used before it is fetched again.
// New models arrive every few months, so a week is plenty and keeps network
// use near zero on slow or metered connections.
const CacheTTL = 7 * 24 * time.Hour

// clockSlack allows for a cache written by a machine whose clock was a little
// ahead. A FetchedAt further in the future than this means the clock was
// wrong (old laptops with a flat CMOS battery), so the cache counts as stale.
const clockSlack = time.Hour

// FallbackDefault is the model used when no list could be fetched yet and
// the user hasn't picked one: a fast, low-cost model. Its alias always
// points at the latest snapshot.
const FallbackDefault = "claude-haiku-4-5"

// Tier groups models by speed and price.
type Tier int

// Tiers, from cheapest to most capable.
const (
	TierOther    Tier = iota // unknown family
	TierFast                 // Haiku: fastest and cheapest
	TierBalanced             // Sonnet
	TierCapable              // Opus and above: most capable, highest cost
)

// TierOf guesses a model's tier from its ID.
func TierOf(id string) Tier {
	id = strings.ToLower(id)
	switch {
	case strings.Contains(id, "haiku"):
		return TierFast
	case strings.Contains(id, "sonnet"):
		return TierBalanced
	case strings.Contains(id, "opus"), strings.Contains(id, "mythos"), strings.Contains(id, "fable"):
		return TierCapable
	}
	return TierOther
}

// Label is a short plain-English description of the tier.
func (t Tier) Label() string {
	switch t {
	case TierFast:
		return "fastest, lowest cost"
	case TierBalanced:
		return "balanced"
	case TierCapable:
		return "most capable, highest cost"
	}
	return ""
}

// Source says where a Catalog's list came from.
type Source int

// Catalog sources.
const (
	SourceBuiltIn Source = iota // compiled into Featherlight
	SourceCache                 // the cache file, still fresh
	SourceStale                 // the cache file, older than CacheTTL
	SourceAPI                   // fetched just now
)

func (s Source) String() string {
	switch s {
	case SourceCache:
		return "saved list"
	case SourceStale:
		return "saved list (out of date)"
	case SourceAPI:
		return "Anthropic API"
	}
	return "built-in list"
}

// Catalog is a list of models and when it was fetched. It is also the
// cache file's format.
type Catalog struct {
	FetchedAt time.Time       `json:"fetched_at"`
	Models    []api.ModelInfo `json:"models"`
	Source    Source          `json:"-"`
}

// cacheVersion lets a later release change the cache format; a cache with a
// different version is ignored and fetched again.
const cacheVersion = 1

type cacheFile struct {
	Version int `json:"version"`
	Catalog
}

// BuiltIn returns the short list used before the real one can be fetched
// (no key yet, or offline on first run). Aliases always point at the latest
// snapshot of each model.
func BuiltIn() *Catalog {
	return &Catalog{Source: SourceBuiltIn, Models: []api.ModelInfo{
		{ID: FallbackDefault, DisplayName: "Claude Haiku 4.5"},
		{ID: "claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5"},
		{ID: "claude-opus-4-5", DisplayName: "Claude Opus 4.5"},
	}}
}

// Fresh reports whether a catalog fetched from the API is recent enough to
// use without fetching again.
func (c *Catalog) Fresh(now time.Time) bool {
	if c == nil || c.FetchedAt.IsZero() || len(c.Models) == 0 {
		return false
	}
	age := now.Sub(c.FetchedAt)
	return age > -clockSlack && age < CacheTTL
}

// Sorted returns the models newest first (by release date, then ID), so the
// numbered list is stable from run to run. Models without a date (the
// built-in list) keep their order, after dated ones.
func Sorted(ms []api.ModelInfo) []api.ModelInfo {
	out := append([]api.ModelInfo(nil), ms...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.CreatedAt.IsZero() || b.CreatedAt.IsZero() {
			return !a.CreatedAt.IsZero() && b.CreatedAt.IsZero()
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID < b.ID
	})
	return out
}

// Default picks the model to use when the user hasn't chosen one: the newest
// fast model, then the newest balanced one, then the newest of any kind.
func Default(ms []api.ModelInfo) string {
	sorted := Sorted(ms)
	for _, t := range []Tier{TierFast, TierBalanced} {
		for _, m := range sorted {
			if TierOf(m.ID) == t {
				return m.ID
			}
		}
	}
	if len(sorted) > 0 {
		return sorted[0].ID
	}
	return FallbackDefault
}

// Default is Default(c.Models).
func (c *Catalog) Default() string {
	if c == nil {
		return FallbackDefault
	}
	return Default(c.Models)
}

// Find returns the model with exactly this ID.
func (c *Catalog) Find(id string) (api.ModelInfo, bool) {
	if c != nil {
		for _, m := range c.Models {
			if m.ID == id {
				return m, true
			}
		}
	}
	return api.ModelInfo{}, false
}

// Resolve returns the model to use: the user's choice when set, otherwise
// the catalog's default.
func Resolve(chosen string, c *Catalog) string {
	if s := strings.TrimSpace(chosen); s != "" {
		return s
	}
	return c.Default()
}

// MatchError explains why a model choice didn't match exactly one model.
type MatchError struct {
	Query      string
	Candidates []string // IDs that matched, when more than one did
}

func (e *MatchError) Error() string {
	if len(e.Candidates) > 0 {
		return fmt.Sprintf("%q matches more than one model: %s", e.Query, strings.Join(e.Candidates, ", "))
	}
	return fmt.Sprintf("no model matches %q", e.Query)
}

// Match finds the model a user meant. It accepts, in order: a number from
// the list shown by 'featherlight models' (1 = first), an exact ID, a
// display name ("Claude Sonnet 4.5", any case), a family word ("haiku",
// "sonnet", "opus": the newest of that family), or a piece of an ID that
// only one model contains ("sonnet-4-5").
func (c *Catalog) Match(query string) (api.ModelInfo, error) {
	q := strings.TrimSpace(query)
	if c == nil || q == "" {
		return api.ModelInfo{}, &MatchError{Query: query}
	}
	sorted := Sorted(c.Models)
	if n, err := strconv.Atoi(q); err == nil {
		if n >= 1 && n <= len(sorted) {
			return sorted[n-1], nil
		}
		return api.ModelInfo{}, &MatchError{Query: query}
	}
	lq := strings.ToLower(q)
	for _, m := range sorted {
		if m.ID == q || strings.ToLower(m.ID) == lq {
			return m, nil
		}
	}
	for _, m := range sorted {
		if strings.ToLower(m.DisplayName) == lq || strings.ToLower(strings.TrimPrefix(strings.ToLower(m.DisplayName), "claude ")) == lq {
			return m, nil
		}
	}
	family := map[string]Tier{"haiku": TierFast, "sonnet": TierBalanced, "opus": TierCapable}
	if t, ok := family[strings.TrimPrefix(lq, "claude ")]; ok {
		for _, m := range sorted {
			if TierOf(m.ID) == t && strings.Contains(strings.ToLower(m.ID), strings.TrimPrefix(lq, "claude ")) {
				return m, nil
			}
		}
	}
	var hits []api.ModelInfo
	for _, m := range sorted {
		if strings.Contains(strings.ToLower(m.ID), lq) {
			hits = append(hits, m)
		}
	}
	switch len(hits) {
	case 0:
		return api.ModelInfo{}, &MatchError{Query: query}
	case 1:
		return hits[0], nil
	}
	ids := make([]string, len(hits))
	for i, m := range hits {
		ids[i] = m.ID
	}
	return api.ModelInfo{}, &MatchError{Query: query, Candidates: ids}
}

// LoadCache reads the cache file. A missing, damaged or old-format cache
// gives (nil, nil): it is only a cache, and will be fetched again.
func LoadCache(store *config.Store) (*Catalog, error) {
	b, err := store.ReadFile(CacheFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var f cacheFile
	if json.Unmarshal(b, &f) != nil || f.Version != cacheVersion || len(f.Models) == 0 {
		return nil, nil
	}
	c := f.Catalog
	c.Source = SourceCache
	return &c, nil
}

// SaveCache writes the cache file.
func SaveCache(store *config.Store, c *Catalog) error {
	b, err := json.MarshalIndent(cacheFile{Version: cacheVersion, Catalog: *c}, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(CacheFile, append(b, '\n'))
}

// CacheError means the list was fetched but couldn't be saved. The catalog
// returned with it is good to use.
type CacheError struct{ Err error }

func (e *CacheError) Error() string { return "couldn't save the model list: " + e.Err.Error() }
func (e *CacheError) Unwrap() error { return e.Err }

// Lister fetches the model list; *api.Client is one.
type Lister interface {
	ListModels(ctx context.Context) ([]api.ModelInfo, error)
}

// Get returns the best model list available. With refresh false, a fresh
// cache is used without touching the network. Otherwise the list is fetched
// (lister may be nil when there is no API key) and cached. If fetching
// fails, Get still returns a usable catalog (the old cache, or the built-in
// list) together with the error, so callers can carry on and explain.
func Get(ctx context.Context, store *config.Store, lister Lister, refresh bool, now time.Time) (*Catalog, error) {
	cached, cerr := LoadCache(store)
	if cerr != nil {
		cached = nil
	}
	if !refresh && cached.Fresh(now) {
		return cached, nil
	}
	fallback := func(err error) (*Catalog, error) {
		if cached != nil {
			cached.Source = SourceStale
			if cached.Fresh(now) {
				cached.Source = SourceCache
			}
			return cached, err
		}
		return BuiltIn(), err
	}
	if lister == nil {
		return fallback(api.ErrNoAPIKey)
	}
	ms, err := lister.ListModels(ctx)
	if err != nil {
		return fallback(err)
	}
	if len(ms) == 0 {
		return fallback(errors.New("the API returned an empty model list"))
	}
	c := &Catalog{FetchedAt: now.UTC(), Models: ms, Source: SourceAPI}
	if err := SaveCache(store, c); err != nil {
		// Not fatal: the list is still good for this run.
		return c, &CacheError{Err: err}
	}
	return c, nil
}
