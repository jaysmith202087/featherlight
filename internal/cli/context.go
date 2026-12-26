package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/cost"
	"github.com/jaysmith202087/featherlight/internal/trim"
)

// This file holds context management for chats: the token budget that
// limits how much of a long conversation is sent with each message
// (/context, 'setup --context') and prompt caching ('setup --cache').

// parseBudget reads a context budget: a number of tokens ("20000",
// "20,000", "20k"), "default" or "off". It returns the value to store in
// config.json: a token count, 0 for the default or -1 for off.
func parseBudget(s string) (int, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "default":
		return 0, nil
	case "off", "none", "no", "all", "unlimited":
		return -1, nil
	case "":
		return 0, errors.New("give a number of tokens, default or off")
	}
	v = strings.TrimSpace(strings.TrimSuffix(v, "tokens"))
	mult := 1
	if strings.HasSuffix(v, "k") {
		mult, v = 1000, strings.TrimSpace(strings.TrimSuffix(v, "k"))
	}
	v = strings.NewReplacer(",", "", "_", "", " ", "").Replace(v)
	n, err := strconv.Atoi(v)
	if err != nil {
		f, ferr := strconv.ParseFloat(v, 64)
		if ferr != nil || mult == 1 {
			return 0, fmt.Errorf("%q isn't a number of tokens (try 20000, 20k, default or off)", s)
		}
		n = int(f * float64(mult))
		mult = 1
	}
	n *= mult
	if n == 0 {
		return 0, errors.New("a budget of 0 would send nothing; use off to always send the whole conversation")
	}
	if n < trim.MinBudget || n > trim.MaxBudget {
		return 0, fmt.Errorf("the budget must be between %s and %s tokens (or off)", groupDigits(trim.MinBudget), groupDigits(trim.MaxBudget))
	}
	return n, nil
}

// describeBudget explains the context_budget setting, for 'setup --show'.
func describeBudget(cfg config.Config) string {
	b := cfg.Budget()
	switch {
	case b == 0:
		return "off (chats always send the whole conversation)"
	case cfg.ContextBudget == 0:
		return groupDigits(b) + " tokens (Featherlight's default; past it, the oldest messages stop being sent)"
	}
	return groupDigits(b) + " tokens (past it, the oldest messages stop being sent)"
}

// setupContext saves the context budget ('featherlight setup --context').
func setupContext(env Env, store *config.Store, value string) int {
	n, err := parseBudget(value)
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight: --context:", err)
		return ExitUsage
	}
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Fix or delete that file, then try again.")
		return ExitError
	}
	cfg.ContextBudget = n
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if n < 0 {
		fmt.Fprintln(env.Stdout, "Context budget is off: chats send the whole conversation with every message.")
		fmt.Fprintln(env.Stdout, "Long chats will cost more with each message; /cost in a chat shows the total.")
		return ExitOK
	}
	fmt.Fprintf(env.Stdout, "Context budget: %s.\n", describeBudget(cfg))
	fmt.Fprintln(env.Stdout, "Older messages stay on screen and in saved chats; Claude just stops seeing them.")
	return ExitOK
}

// setupCache turns prompt caching on or off ('featherlight setup --cache').
func setupCache(env Env, store *config.Store, value string) int {
	var on bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "yes", "true", "1":
		on = true
	case "off", "no", "false", "0":
	default:
		fmt.Fprintf(env.Stderr, "featherlight: --cache takes on or off, not %q\n", value)
		return ExitUsage
	}
	cfg, err := store.Load()
	if err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		fmt.Fprintln(env.Stderr, "Fix or delete that file, then try again.")
		return ExitError
	}
	cfg.NoPromptCache = !on
	if err := store.Save(cfg); err != nil {
		fmt.Fprintln(env.Stderr, "featherlight:", err)
		return ExitError
	}
	if on {
		fmt.Fprintln(env.Stdout, "Prompt caching is on: in a chat, the part of the conversation Claude has")
		fmt.Fprintln(env.Stdout, "already seen costs about a tenth as much on your next message (within 5 minutes).")
	} else {
		fmt.Fprintln(env.Stdout, "Prompt caching is off: every message pays the full price for the whole conversation.")
	}
	return ExitOK
}

// messageText is the text of every block of m.
func messageText(m api.Message) string {
	if len(m.Content) == 1 {
		return m.Content[0].Text
	}
	var b strings.Builder
	for _, c := range m.Content {
		b.WriteString(c.Text)
	}
	return b.String()
}

// contextPlan works out how much of the conversation to send now. raw is
// the uncorrected estimate of what will be sent, for calibrating the
// estimator once the API reports the real size.
func (c *chat) contextPlan() (p trim.Plan, raw int) {
	sizes := make([]int, len(c.history))
	for i, m := range c.history {
		sizes[i] = c.est.Tokens(messageText(m))
	}
	system := 0
	if c.system != "" {
		system = c.est.Tokens(c.system)
	}
	p = trim.Fit(sizes, system, c.from, c.sess.budget)
	if c.system != "" {
		raw = trim.Estimate(c.system)
	}
	for _, m := range c.history[p.From:] {
		raw += trim.Estimate(messageText(m))
	}
	return p, raw
}

// prepare decides what to send for the new message just added to the
// history, tells the user when older messages stop being sent, and
// returns the messages to send (without cache breakpoints) and their raw
// estimated size.
func (c *chat) prepare() ([]api.Message, int) {
	p, raw := c.contextPlan()
	c.from = p.From
	errw := c.env.Stderr
	if p.Trimmed {
		kept := len(c.history) - p.From
		fmt.Fprintf(errw, "(The conversation is now over the %s-token budget, so the oldest %d %s no longer sent: Claude sees the newest %d. Everything stays on screen and in saved chats. /context shows more.)\n",
			groupDigits(c.sess.budget), p.From, plural(p.From, "message is", "messages are"), kept)
	}
	if p.Over {
		fmt.Fprintf(errw, "(Your message is about %s tokens, over the %s-token budget on its own. Sending it anyway.)\n",
			groupDigits(p.Tokens), groupDigits(c.sess.budget))
	}
	return append([]api.Message(nil), c.history[p.From:]...), raw
}

// cacheRefused reports whether err is the API turning down a cache
// breakpoint (an old model, or an account or proxy without prompt
// caching), in which case the request is sent again without one.
func cacheRefused(err error) bool {
	var ae *api.APIError
	if !errors.As(err, &ae) || ae.StatusCode != 400 {
		return false
	}
	return strings.Contains(strings.ToLower(ae.Message), "cach") // cache_control, caching
}

// addCacheSavings counts what prompt caching saved on one reply.
func (c *chat) addCacheSavings(model string, u api.Usage) {
	m := c.sess.meter
	if m == nil || (u.CacheReadInputTokens == 0 && u.CacheCreationInputTokens == 0) {
		return
	}
	if p, ok := m.prices.Lookup(model); ok {
		c.cacheSaved += p.CacheSavings(u)
		c.cachePriced = true
	}
}

// cmdContext shows how much of the conversation is sent with each message,
// or changes the budget for this chat.
func (c *chat) cmdContext(arg string) bool {
	out := c.env.Stdout
	if arg != "" {
		n, err := parseBudget(arg)
		if err != nil {
			c.errorf("%v", err)
			return false
		}
		switch {
		case n < 0:
			c.sess.budget = 0
		case n == 0:
			c.sess.budget = config.Config{ContextBudget: c.sess.budgetSet}.Budget()
			if c.sess.budgetSet < 0 {
				c.sess.budget = config.DefaultContextBudget
			}
		default:
			c.sess.budget = n
		}
		c.budgetChanged = true
		c.from = 0 // start again from the oldest message; the next message trims as needed
		if c.sess.budget == 0 {
			fmt.Fprintln(out, "No budget for this chat: Claude will see the whole conversation again from your next message.")
		} else {
			fmt.Fprintf(out, "Budget for this chat: %s tokens. Claude will see as much of the conversation as fits, from your next message.\n", groupDigits(c.sess.budget))
		}
		fmt.Fprintln(out, "(To keep a budget for every chat, leave and run: featherlight setup --context <tokens|off>)")
		return false
	}

	n := len(c.history)
	p, _ := c.contextPlan()
	if n == 0 {
		fmt.Fprintln(out, "Nothing to send yet: the conversation is empty.")
	} else {
		fmt.Fprintf(out, "Conversation: %d %s, about %s tokens", n, plural(n, "message", "messages"), groupDigits(p.Total))
		if c.system != "" {
			fmt.Fprint(out, " with the instructions")
		}
		fmt.Fprintln(out, ".")
		switch {
		case p.From == 0:
			fmt.Fprintln(out, "Sent with your next message: all of it.")
		default:
			fmt.Fprintf(out, "Sent with your next message: the newest %d (about %s tokens). The oldest %d stay here\n",
				n-p.From, groupDigits(p.Tokens), p.From)
			fmt.Fprintln(out, "and in saved chats, but Claude no longer sees them.")
		}
	}
	switch {
	case c.sess.budget == 0:
		fmt.Fprintln(out, "Budget: off. The whole conversation is sent every time, so each message costs more")
		fmt.Fprintln(out, "than the one before. Type /context 32000 to set one for this chat.")
	default:
		src := "your setting"
		if c.budgetChanged {
			src = "this chat only"
		} else if c.sess.budgetSet == 0 {
			src = "Featherlight's default"
		}
		fmt.Fprintf(out, "Budget: %s tokens (%s). Past it, the oldest messages stop being sent,\n", groupDigits(c.sess.budget), src)
		fmt.Fprintf(out, "down to about %s tokens, so a few more messages fit before it trims again.\n", groupDigits(trim.Target(c.sess.budget)))
	}
	switch {
	case !c.sess.cache && c.cacheBroken:
		fmt.Fprintln(out, "Prompt caching: off for this chat (the API turned it down).")
	case !c.sess.cache:
		fmt.Fprintln(out, "Prompt caching: off ('featherlight setup --cache on' turns it on).")
	default:
		fmt.Fprintln(out, "Prompt caching: on. What Claude has already seen costs about a tenth as much when")
		fmt.Fprintln(out, "you reply within 5 minutes. (Short chats are too small to cache: about 1,000-4,000 tokens")
		fmt.Fprintln(out, "minimum, depending on the model.)")
		if l := c.lastUsage; c.replies > 0 && cost.PromptTokens(l) > 0 {
			fmt.Fprintf(out, "  last reply: %s of %s tokens read from the cache, %s written to it\n",
				groupDigits(l.CacheReadInputTokens), groupDigits(cost.PromptTokens(l)), groupDigits(l.CacheCreationInputTokens))
		}
		if c.cachePriced {
			if c.cacheSaved >= 0 {
				fmt.Fprintf(out, "  saved so far: about %s\n", cost.FormatUSD(c.cacheSaved))
			} else {
				fmt.Fprintf(out, "  so far: about %s extra (what was cached hasn't been reused yet)\n", cost.FormatUSD(-c.cacheSaved))
			}
		}
	}
	fmt.Fprintln(out, "Change: /context <tokens> or /context off for this chat; /new starts a fresh, cheap chat.")
	return false
}
