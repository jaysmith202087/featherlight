package cost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// SpendingFileName keeps the estimated spending per month, in the settings
// folder. It holds only totals: no messages, no model names, no times.
const SpendingFileName = "spending.json"

// SpendingVersion is the spending.json format this build writes.
const SpendingVersion = 1

// keepMonths is how many months of totals are kept.
const keepMonths = 12

// Month is the estimated spending of one calendar month (local time).
type Month struct {
	// USD is the estimated cost of the replies that had a known price.
	USD float64 `json:"usd"`
	// Replies counts every reply, priced or not.
	Replies int `json:"replies"`
	// Unpriced counts replies from models with no price in the table, whose
	// cost is not in USD.
	Unpriced int `json:"unpriced,omitempty"`
}

// Ledger is the contents of spending.json.
type Ledger struct {
	Version int              `json:"version"`
	Months  map[string]Month `json:"months"`
}

// MonthKey is the ledger key for the month containing t: "2026-12".
func MonthKey(t time.Time) string { return t.Format("2006-01") }

// ParseLedger reads spending.json. Empty input is an empty ledger.
func ParseLedger(b []byte) (Ledger, error) {
	l := Ledger{Version: SpendingVersion, Months: map[string]Month{}}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}))
	if len(b) == 0 {
		return l, nil
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return Ledger{Version: SpendingVersion, Months: map[string]Month{}},
			fmt.Errorf("the spending record is damaged (%v)", err)
	}
	if l.Months == nil {
		l.Months = map[string]Month{}
	}
	for k, m := range l.Months {
		if _, err := time.Parse("2006-01", k); err != nil || m.USD < 0 || m.Replies < 0 || m.Unpriced < 0 {
			delete(l.Months, k) // ignore entries a hand edit broke
		}
	}
	l.Version = SpendingVersion
	return l, nil
}

// Add records one reply in the month containing now. priced is false when
// the model had no price (usd is then ignored).
func (l *Ledger) Add(now time.Time, usd float64, priced bool) Month {
	if l.Months == nil {
		l.Months = map[string]Month{}
	}
	k := MonthKey(now)
	m := l.Months[k]
	m.Replies++
	if priced && usd > 0 {
		m.USD += usd
	}
	if !priced {
		m.Unpriced++
	}
	l.Months[k] = m
	l.trim()
	return m
}

// trim keeps only the newest keepMonths months.
func (l *Ledger) trim() {
	if len(l.Months) <= keepMonths {
		return
	}
	keys := l.Keys()
	for _, k := range keys[keepMonths:] {
		delete(l.Months, k)
	}
}

// Keys returns the months recorded, newest first.
func (l Ledger) Keys() []string {
	keys := make([]string, 0, len(l.Months))
	for k := range l.Months {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(keys)))
	return keys
}

// Month returns the totals for the month containing t.
func (l Ledger) Month(t time.Time) Month { return l.Months[MonthKey(t)] }

// Marshal writes the ledger as spending.json.
func (l Ledger) Marshal() []byte {
	l.Version = SpendingVersion
	if l.Months == nil {
		l.Months = map[string]Month{}
	}
	b, _ := json.MarshalIndent(l, "", "  ")
	return append(b, '\n')
}

// Cap levels, from CapLevel.
const (
	CapNone = iota // no cap set, or well under it
	CapNear        // at or over WarnFraction of the cap
	CapOver        // at or over the cap
)

// WarnFraction is how much of the cap can be spent before the first warning.
const WarnFraction = 0.8

// CapLevel says how spent compares with a monthly cap (0 = no cap).
func CapLevel(spent, cap float64) int {
	switch {
	case cap <= 0:
		return CapNone
	case spent >= cap:
		return CapOver
	case spent >= cap*WarnFraction:
		return CapNear
	}
	return CapNone
}
