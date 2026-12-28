package lineedit

import "sync"

// DefaultHistorySize is how many lines a History keeps when Max is 0.
const DefaultHistorySize = 500

// History is the list of earlier lines that Up and Down step through. It
// lives in memory for one session. It is safe for concurrent use.
type History struct {
	// Max is the most lines kept; the oldest are dropped first. 0 means
	// DefaultHistorySize.
	Max int

	mu    sync.Mutex
	lines []string
}

// Add appends a line. Empty lines (only spaces) and a repeat of the latest
// line are skipped.
func (h *History) Add(line string) {
	if isBlank(line) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.lines); n > 0 && h.lines[n-1] == line {
		return
	}
	h.lines = append(h.lines, line)
	max := h.Max
	if max <= 0 {
		max = DefaultHistorySize
	}
	if len(h.lines) > max {
		h.lines = append([]string{}, h.lines[len(h.lines)-max:]...)
	}
}

// Lines returns a copy of the history, oldest first.
func (h *History) Lines() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string{}, h.lines...)
}

// Len returns the number of lines kept.
func (h *History) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.lines)
}

func isBlank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' {
			return false
		}
	}
	return true
}

// historyCursor walks a snapshot of the history during one ReadLine. Lines
// edited while browsing are remembered until Enter, as in bash, so going
// down and back up doesn't lose changes; the line being typed before the
// first Up is kept as the bottom entry.
type historyCursor struct {
	lines []string // snapshot, with the draft as the last entry
	i     int
}

func (h *History) cursor() *historyCursor {
	lines := h.Lines()
	lines = append(lines, "")
	return &historyCursor{lines: lines, i: len(lines) - 1}
}

func (c *historyCursor) prev(current string) (string, bool) {
	if c.i == 0 {
		return "", false
	}
	c.lines[c.i] = current
	c.i--
	return c.lines[c.i], true
}

func (c *historyCursor) next(current string) (string, bool) {
	if c.i >= len(c.lines)-1 {
		return "", false
	}
	c.lines[c.i] = current
	c.i++
	return c.lines[c.i], true
}
