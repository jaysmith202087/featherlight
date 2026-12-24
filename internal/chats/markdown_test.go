package chats

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
)

func mdChat() *Chat {
	return &Chat{
		Title:   "Wifi on an old netbook",
		Model:   "claude-haiku-4-5-20251001",
		System:  "Answer briefly.\n\nUse plain words.",
		Created: time.Date(2026, 12, 23, 16, 41, 0, 0, time.UTC),
		Updated: time.Date(2026, 12, 23, 16, 52, 0, 0, time.UTC),
		Messages: []api.Message{
			api.UserText("How do I fix my wifi?\nIt drops every hour."),
			api.AssistantText("Try this:\n\n1. Update the driver.\n2. Turn off power saving:\n\n```sh\niw dev wlan0 set power_save off\n```"),
		},
	}
}

func TestMarkdownLayout(t *testing.T) {
	got := string(Markdown(mdChat(), MarkdownOptions{}))
	want := "# Wifi on an old netbook\n\n" +
		"*Model: claude-haiku-4-5-20251001, Started: 2026-12-23 16:41 UTC, Last saved: 2026-12-23 16:52 UTC, 2 messages*\n\n" +
		"**Instructions for Claude:**\n\n> Answer briefly.\n>\n> Use plain words.\n\n" +
		"---\n\n## You\n\nHow do I fix my wifi?\nIt drops every hour.\n\n" +
		"---\n\n## Claude\n\nTry this:\n\n1. Update the driver.\n2. Turn off power saving:\n\n```sh\niw dev wlan0 set power_save off\n```\n"
	if got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
}

func TestMarkdownCRLFAndLocation(t *testing.T) {
	loc := time.FixedZone("EST", -5*3600)
	got := string(Markdown(mdChat(), MarkdownOptions{CRLF: true, Location: loc}))
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Error("a bare LF is left with CRLF on")
	}
	if strings.Contains(got, "\r\r") {
		t.Error("doubled CR")
	}
	if !strings.Contains(got, "Started: 2026-12-23 11:41 EST") {
		t.Errorf("time zone not used:\n%s", got)
	}
	if !strings.HasSuffix(got, "```\r\n") {
		t.Errorf("should end with one CRLF: %q", got[len(got)-10:])
	}
}

func TestMarkdownMinimal(t *testing.T) {
	c := &Chat{Messages: []api.Message{api.UserText("  # Hello *there*\nsecond"), api.AssistantText("Hi")}}
	got := string(Markdown(c, MarkdownOptions{}))
	if !strings.HasPrefix(got, "# \\# Hello \\*there\\*\n\n*2 messages*\n\n---\n\n## You\n\n") {
		t.Errorf("title from the first message, escaped; no dates:\n%s", got)
	}
	if strings.Contains(got, "Instructions") || strings.Contains(got, "Model:") {
		t.Errorf("empty fields shown:\n%s", got)
	}
	empty := string(Markdown(&Chat{}, MarkdownOptions{}))
	if empty != "# Conversation with Claude\n\n*0 messages*\n" {
		t.Errorf("empty chat = %q", empty)
	}
}

func TestMarkdownRemovesControlCharacters(t *testing.T) {
	c := &Chat{
		Title: "Evil\x1b]0;pwned\x07 title\r\nline",
		Messages: []api.Message{
			api.UserText("a\x1b[31mred\x1b[0m\tz\r\nnext\rlast\u0085!"),
			api.AssistantText("bad \xff byte"),
		},
	}
	got := string(Markdown(c, MarkdownOptions{}))
	for _, bad := range []string{"\x1b", "\x07", "\r", "\u0085", "\xff"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q left in:\n%q", bad, got)
		}
	}
	if !strings.Contains(got, "# Evil\\]0;pwned title line\n") {
		t.Errorf("title = %q", got)
	}
	if !strings.Contains(got, "a[31mred[0m\tz\nnext\nlast!") {
		t.Errorf("tab and line ends not kept: %q", got)
	}
	if !strings.Contains(got, "bad \uFFFD byte") {
		t.Errorf("invalid UTF-8 not replaced: %q", got)
	}
}

func TestCloseFences(t *testing.T) {
	cases := []struct{ in, want string }{
		{"no code", "no code"},
		{"```go\nx := 1\n```", "```go\nx := 1\n```"},
		{"```go\nx := 1", "```go\nx := 1\n```"},
		{"````\n```\nstill code", "````\n```\nstill code\n````"},
		{"~~~\ncode", "~~~\ncode\n~~~"},
		{"~~~\n```\n~~~", "~~~\n```\n~~~"},
		{"```\na\n```\n\n```py\nb", "```\na\n```\n\n```py\nb\n```"},
		{"    ```\nindented code, not a fence", "    ```\nindented code, not a fence"},
		{"use ``x`` inline", "use ``x`` inline"},
		{"```js `bad` info\nnot a fence", "```js `bad` info\nnot a fence"},
		{"```\ncode\n``` trailing", "```\ncode\n``` trailing\n```"},
	}
	for _, tc := range cases {
		if got := closeFences(tc.in); got != tc.want {
			t.Errorf("closeFences(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMarkdownStoppedReplyClosesFence(t *testing.T) {
	c := &Chat{Messages: []api.Message{api.UserText("code?"), api.AssistantText("Here:\n```python\nprint(1")}}
	got := string(Markdown(c, MarkdownOptions{}))
	if !strings.HasSuffix(got, "```python\nprint(1\n```\n") {
		t.Errorf("open fence not closed:\n%s", got)
	}
}

func TestExpandPathExt(t *testing.T) {
	home := filepath.FromSlash("/home/ann")
	got, err := ExpandPathExt("~/notes/trip", home, MarkdownExt)
	if err != nil || got != filepath.Join(home, "notes", "trip.md") {
		t.Errorf("got %q, %v", got, err)
	}
	got, err = ExpandPathExt("~/notes/trip.txt", home, MarkdownExt)
	if err != nil || got != filepath.Join(home, "notes", "trip.txt") {
		t.Errorf("own extension kept: %q, %v", got, err)
	}
	if got, _ := ExpandPath("~/x", home); got != filepath.Join(home, "x.json") {
		t.Errorf("ExpandPath = %q", got)
	}
}
