package chats

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jaysmith202087/featherlight/internal/attach"
)

// MarkdownExt is the file extension of exported chats.
const MarkdownExt = ".md"

// MarkdownOptions changes how a chat is written as Markdown.
type MarkdownOptions struct {
	// CRLF ends lines with "\r\n" instead of "\n". Notepad before Windows 10
	// (1809) shows a file with bare "\n" line ends as one long line, so
	// exports made on Windows use CRLF.
	CRLF bool
	// Location is the time zone for the dates in the header; nil means UTC.
	Location *time.Location
}

// Markdown returns c as a Markdown document meant for people: a title, a
// short header (model, dates, instructions) and then each message under a
// "You" or "Claude" heading. Claude already writes Markdown, so replies are
// copied as they are. Two things are changed so the document always reads
// well and is safe to print in a terminal:
//
//   - control characters (escape codes, for example) are removed, keeping
//     tabs and line breaks;
//   - a message that opens a ``` code block without closing it (a reply
//     stopped half-way, say) gets the closing fence, so it can't swallow
//     the rest of the document.
//
// Attached files are listed by name and length, not copied in: they can be
// far longer than the conversation. The JSON file has their full text.
//
// The JSON file stays the copy Featherlight reads back; Markdown is for
// reading, printing, pasting into notes or sharing.
func Markdown(c *Chat, opt MarkdownOptions) []byte {
	loc := opt.Location
	if loc == nil {
		loc = time.UTC
	}
	var b strings.Builder
	title := oneLine(c.Title)
	if title == "" && len(c.Messages) > 0 && len(c.Messages[0].Content) > 0 {
		_, first := attach.Split(c.Messages[0])
		title = Title(first, 60)
	}
	if title == "" {
		title = "Conversation with Claude"
	}
	b.WriteString("# " + escapeLine(title) + "\n\n")

	var meta []string
	if m := oneLine(c.Model); m != "" {
		meta = append(meta, "Model: "+escapeLine(m))
	}
	if !c.Created.IsZero() {
		meta = append(meta, "Started: "+c.Created.In(loc).Format("2006-01-02 15:04 MST"))
	}
	if !c.Updated.IsZero() && !c.Updated.Equal(c.Created) {
		meta = append(meta, "Last saved: "+c.Updated.In(loc).Format("2006-01-02 15:04 MST"))
	}
	n := len(c.Messages)
	if n == 1 {
		meta = append(meta, "1 message")
	} else {
		meta = append(meta, strconv.Itoa(n)+" messages")
	}
	b.WriteString("*" + strings.Join(meta, ", ") + "*\n\n")

	if sys := strings.TrimSpace(clean(c.System)); sys != "" {
		b.WriteString("**Instructions for Claude:**\n\n")
		for _, l := range strings.Split(sys, "\n") {
			if l == "" {
				b.WriteString(">\n")
			} else {
				b.WriteString("> " + l + "\n")
			}
		}
		b.WriteString("\n")
	}

	for _, m := range c.Messages {
		b.WriteString("---\n\n")
		if m.Role == "user" {
			b.WriteString("## You\n\n")
		} else {
			b.WriteString("## Claude\n\n")
		}
		files, words := attach.Split(m)
		for _, f := range files {
			n := f.Lines()
			unit := " lines"
			if n == 1 {
				unit = " line"
			}
			b.WriteString("*Attached: " + escapeLine(oneLine(f.Name)) + " (" + strconv.Itoa(n) + unit + ")*\n\n")
		}
		text := strings.Trim(clean(words), "\n")
		b.WriteString(closeFences(text) + "\n\n")
	}
	out := strings.TrimRight(b.String(), "\n") + "\n"
	if opt.CRLF {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out)
}

// clean removes control characters except tab and line feed, turns "\r\n"
// and lone "\r" into "\n", and replaces invalid UTF-8.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if strings.IndexFunc(s, isUnwanted) < 0 && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(s[i:]); size == 1 {
				b.WriteRune('\uFFFD')
				continue
			}
		}
		if isUnwanted(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUnwanted(r rune) bool {
	if r == '\t' || r == '\n' {
		return false
	}
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)
}

// oneLine cleans s and joins its lines with spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(clean(s)), " ")
}

// escapeLine stops a title from being read as something other than text
// (a "#" heading inside a heading, a leading list marker and so on) by
// escaping Markdown's punctuation.
func escapeLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\`*_[]<>#|", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// closeFences adds a closing ``` (or ~~~) when text opens a fenced code
// block and never closes it.
func closeFences(text string) string {
	open := ""
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) > 3 {
			continue // indented code, not a fence
		}
		fence := fenceOf(t)
		if fence == "" {
			continue
		}
		switch {
		case open == "":
			open = fence
		case fence[0] == open[0] && len(fence) >= len(open) && strings.TrimSpace(t[len(fence):]) == "":
			open = ""
		}
	}
	if open == "" {
		return text
	}
	return text + "\n" + open
}

// fenceOf returns the run of three or more backticks or tildes that starts
// line, or "".
func fenceOf(line string) string {
	if line == "" || (line[0] != '`' && line[0] != '~') {
		return ""
	}
	i := 0
	for i < len(line) && line[i] == line[0] {
		i++
	}
	if i < 3 {
		return ""
	}
	if line[0] == '`' && strings.ContainsRune(line[i:], '`') {
		return "" // backticks can't appear in a backtick fence's info string
	}
	return line[:i]
}
