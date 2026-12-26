// Package trim decides how much of a long conversation to send to Claude.
//
// Every message in a chat resends the whole conversation so far, so a long
// chat costs more with each message. Featherlight keeps that in check with a
// token budget: when the conversation grows past it, the oldest messages
// stop being sent (they stay on screen and in saved chats).
//
// Trimming changes the start of the prompt, which throws away the prompt
// cache (see api.WithCacheBreakpoint). So when the budget is passed, Fit
// trims down to three quarters of it rather than just under it: the next
// several messages then fit without trimming again, and each of them can
// read the conversation from the cache at a tenth of the price.
//
// Token counts here are estimates made without asking the API (counting
// costs a request, which is slow on an old connection). Estimator starts
// with a deliberately high guess and corrects it with the real counts the
// API reports after each reply.
package trim

import (
	"unicode/utf8"
)

// Budget limits.
const (
	// MinBudget is the smallest budget allowed: enough for a long message
	// and its reply.
	MinBudget = 2000
	// MaxBudget is the largest budget allowed (the largest context window
	// any current model offers).
	MaxBudget = 1000000
)

// perMessage is the estimated overhead of one message (role and framing).
const perMessage = 4

// Estimate returns a rough token count for one message of text, on the high
// side. English and code average about four characters per token; Estimate
// counts one token per three and a half ASCII characters, and one per
// character for everything else (Chinese, Japanese and Korean characters
// and emoji are often a token each or more; accented Latin, Greek and
// Cyrillic letters need fewer, so they are overestimated).
func Estimate(s string) int {
	ascii, other := 0, 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			ascii++
			i++
			continue
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		other++
		i += n
	}
	return (ascii*2+6)/7 + other + perMessage
}

// Estimator turns Estimate's guesses into better ones by comparing them
// with the real prompt sizes the API reports. The zero value is ready to
// use and returns Estimate's numbers unchanged.
type Estimator struct {
	ratio float64 // real / estimated; 0 means not calibrated yet
}

// Tokens is the corrected estimate for one message of text.
func (e *Estimator) Tokens(s string) int {
	return e.Scale(Estimate(s))
}

// Scale corrects a raw Estimate total.
func (e *Estimator) Scale(raw int) int {
	if e == nil || e.ratio == 0 {
		return raw
	}
	n := int(float64(raw)*e.ratio + 0.5)
	if n < 1 && raw > 0 {
		n = 1
	}
	return n
}

// Calibrate records that a prompt whose raw Estimate total was estimated
// came to actual tokens. Small prompts are ignored (fixed overheads make
// them misleading), and the correction is kept between a quarter and twice
// the raw estimate so one odd reply can't make trimming much too eager or
// much too lax. Each new reading counts for half, so the estimate follows
// a change of language or model within a few replies.
func (e *Estimator) Calibrate(estimated, actual int) {
	if e == nil || estimated < 200 || actual <= 0 {
		return
	}
	r := float64(actual) / float64(estimated)
	if r < 0.25 {
		r = 0.25
	}
	if r > 2 {
		r = 2
	}
	if e.ratio == 0 {
		e.ratio = r
	} else {
		e.ratio = (e.ratio + r) / 2
	}
}

// Ratio reports the current correction (1 when not calibrated).
func (e *Estimator) Ratio() float64 {
	if e == nil || e.ratio == 0 {
		return 1
	}
	return e.ratio
}

// Plan says which messages to send.
type Plan struct {
	// From is the index of the first message to send. Messages before it
	// are kept but not sent.
	From int
	// Tokens is the estimated size of what will be sent: the instructions
	// plus messages From onwards.
	Tokens int
	// Total is the estimated size of the instructions plus every message.
	Total int
	// Trimmed is set when From moved forward in this call (so the user can
	// be told).
	Trimmed bool
	// Over is set when even the newest message, with the instructions, is
	// over the budget. It is sent anyway: the budget is about cost, and the
	// API will say if the model can't take it.
	Over bool
}

// Target is the size Fit trims down to once a conversation passes budget.
func Target(budget int) int { return budget * 3 / 4 }

// Fit decides which messages to send. sizes holds the estimated tokens of
// each message, oldest first; the messages alternate user, assistant, user,
// ... and the last one is the user's new message. system is the estimated
// size of the instructions. from is where the previous call started (0 for
// a new chat): Fit never moves backwards, so the start of the prompt (and
// with it the prompt cache) stays the same until the budget is passed
// again. budget <= 0 means no budget: everything is sent.
func Fit(sizes []int, system, from, budget int) Plan {
	total := system
	for _, n := range sizes {
		total += n
	}
	if budget <= 0 || len(sizes) == 0 {
		return Plan{From: 0, Tokens: total, Total: total}
	}
	last := len(sizes) - 1
	last -= last % 2 // the newest user message
	if from < 0 {
		from = 0
	}
	from -= from % 2 // always start with a user message
	if from > last {
		from = last
	}
	tokens := system
	for _, n := range sizes[from:] {
		tokens += n
	}
	p := Plan{From: from, Tokens: tokens, Total: total}
	if tokens <= budget {
		return p
	}
	target := Target(budget)
	for p.From+2 <= last && p.Tokens > target {
		p.Tokens -= sizes[p.From] + sizes[p.From+1]
		p.From += 2
	}
	p.Trimmed = p.From > from
	p.Over = p.Tokens > budget
	return p
}
