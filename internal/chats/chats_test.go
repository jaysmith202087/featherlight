package chats

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
)

var t0 = time.Date(2026, 12, 23, 16, 41, 0, 0, time.UTC)

func sample() *Chat {
	return &Chat{
		Title:   "Wifi help",
		Model:   "claude-haiku-4-5-20251001",
		System:  "Answer briefly",
		Created: t0,
		Updated: t0.Add(time.Minute),
		Messages: []api.Message{
			api.UserText("How do I fix my wifi? <b>&</b>"),
			api.AssistantText("Restart the router — café ☕ 👋"),
			api.UserText("Thanks"),
			api.AssistantText("You're welcome."),
		},
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "chats")
	p := filepath.Join(dir, "Wifi help.json")
	if err := Save(p, sample()); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	want := sample()
	if got.Format != Format || got.Version != Version {
		t.Errorf("format %q version %d", got.Format, got.Version)
	}
	if got.Title != want.Title || got.Model != want.Model || got.System != want.System ||
		!got.Created.Equal(want.Created) || !got.Updated.Equal(want.Updated) || len(got.Messages) != 4 {
		t.Fatalf("round trip changed the chat: %+v", got)
	}
	for i := range want.Messages {
		if got.Messages[i].Role != want.Messages[i].Role || got.Messages[i].Content[0].Text != want.Messages[i].Content[0].Text {
			t.Errorf("message %d = %+v", i, got.Messages[i])
		}
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "<b>&</b>") {
		t.Errorf("HTML characters escaped in the file: %s", b)
	}
	if runtime.GOOS != "windows" {
		for path, perm := range map[string]os.FileMode{p: 0o600, dir: 0o700} {
			fi, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != perm {
				t.Errorf("%s mode %v, want %v", path, fi.Mode().Perm(), perm)
			}
		}
	}
	// Saving again replaces the file and leaves no temporary files.
	c := sample()
	c.Messages = c.Messages[:2]
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(p); len(got.Messages) != 2 {
		t.Errorf("resave kept %d messages", len(got.Messages))
	}
	des, _ := os.ReadDir(dir)
	if len(des) != 1 {
		t.Errorf("folder holds %d files, want 1", len(des))
	}
}

func TestEncodeEmptyChat(t *testing.T) {
	b, err := Encode(&Chat{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"messages": []`) {
		t.Errorf("empty chat encoded as %s", b)
	}
	c, err := Decode(b)
	if err != nil || len(c.Messages) != 0 {
		t.Errorf("Decode = %v, %v", c, err)
	}
}

func TestDecodeRefusesBadFiles(t *testing.T) {
	cases := map[string]string{
		"not json":   `hello`,
		"other json": `{"name": "x"}`,
		"newer":      `{"format":"featherlight-chat","version":99,"messages":[]}`,
		"version 0":  `{"format":"featherlight-chat","version":0,"messages":[]}`,
		"starts with Claude": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"assistant","content":[{"type":"text","text":"hi"}]},
			{"role":"user","content":[{"type":"text","text":"hi"}]}]}`,
		"two users": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"user","content":[{"type":"text","text":"a"}]},
			{"role":"user","content":[{"type":"text","text":"b"}]}]}`,
		"no reply": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"user","content":[{"type":"text","text":"a"}]}]}`,
		"empty text": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"user","content":[{"type":"text","text":"  "}]},
			{"role":"assistant","content":[{"type":"text","text":"b"}]}]}`,
		"no content": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"user","content":[]},
			{"role":"assistant","content":[{"type":"text","text":"b"}]}]}`,
		"image": `{"format":"featherlight-chat","version":1,"messages":[
			{"role":"user","content":[{"type":"image"}]},
			{"role":"assistant","content":[{"type":"text","text":"b"}]}]}`,
	}
	for name, in := range cases {
		if c, err := Decode([]byte(in)); err == nil {
			t.Errorf("%s: accepted: %+v", name, c)
		}
	}
	_, err := Decode([]byte(cases["newer"]))
	if err == nil || !strings.Contains(err.Error(), "newer Featherlight") {
		t.Errorf("newer file: %v", err)
	}
}

func TestDecodeAcceptsBOM(t *testing.T) {
	b, _ := Encode(sample())
	if _, err := Decode(append([]byte{0xEF, 0xBB, 0xBF}, b...)); err != nil {
		t.Error(err)
	}
}

func TestEncodeRefusesBrokenHistory(t *testing.T) {
	c := sample()
	c.Messages = c.Messages[:3]
	if _, err := Encode(c); err == nil {
		t.Error("saved a chat whose last message has no reply")
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing file: %v", err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Errorf("folder: %v", err)
	}
	big := filepath.Join(dir, "big.json")
	f, _ := os.Create(big)
	f.Truncate(MaxFileSize + 10)
	f.Close()
	if _, err := Load(big); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("big file: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`[1,2`), 0o600)
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "bad.json") {
		t.Errorf("bad file error doesn't name the file: %v", err)
	}
}

func TestList(t *testing.T) {
	dir := t.TempDir()
	if l, err := List(filepath.Join(dir, "none")); err != nil || len(l) != 0 {
		t.Fatalf("missing folder: %v %v", l, err)
	}
	for i, n := range []string{"old.json", "new.JSON", "mid.json", ".tmp.json", "notes.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("{}"), 0o600)
		mt := t0.Add(time.Duration(i) * time.Hour)
		if n == "mid.json" {
			mt = t0.Add(30 * time.Minute)
		}
		os.Chtimes(p, mt, mt)
	}
	os.Mkdir(filepath.Join(dir, "sub.json"), 0o700)
	l, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range l {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ","); got != "new,mid,old" {
		t.Errorf("List = %s, want new,mid,old", got)
	}
}

func TestFileName(t *testing.T) {
	ok := map[string]string{
		"Trip plans":            "Trip plans.json",
		"  trip.json ":          "trip.json",
		"a/b:c*d?":              "a-b-c-d-.json",
		"Café ☕":                "Café ☕.json",
		"...hidden":             "hidden.json",
		"ends with dot.":        "ends with dot.json",
		"CON":                   "CON-chat.json",
		"com1":                  "com1-chat.json",
		"COM0":                  "COM0.json",
		"lpt9.txt":              "lpt9.txt-chat.json",
		"line\nbreak":           "line-break.json",
		strings.Repeat("x", 99): strings.Repeat("x", maxNameRunes) + ".json",
	}
	for in, want := range ok {
		got, err := FileName(in)
		if err != nil || got != want {
			t.Errorf("FileName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", "...", "///", ".json"} {
		if got, err := FileName(in); err == nil {
			t.Errorf("FileName(%q) = %q, want an error", in, got)
		}
	}
}

func TestAutoNameAndTitle(t *testing.T) {
	if got := AutoName(t0, "\n  How do I fix my wifi when the router keeps dropping?\nmore"); got != "2026-12-23 1641 How do I fix my wifi when the....json" &&
		got != "2026-12-23 1641 How do I fix my wifi when the.json" {
		t.Errorf("AutoName = %q", got)
	}
	if got := AutoName(t0, "How do I fix it?"); got != "2026-12-23 1641 How do I fix it.json" {
		t.Errorf("AutoName = %q", got)
	}
	if got := AutoName(t0, "a/b: c"); got != "2026-12-23 1641 ab c.json" {
		t.Errorf("AutoName = %q", got)
	}
	if got := AutoName(t0, "???"); got != "2026-12-23 1641.json" {
		t.Errorf("AutoName(???) = %q", got)
	}
	if got := Title("short one", 30); got != "short one" {
		t.Errorf("Title = %q", got)
	}
	if got := Title("one two three four five six seven", 15); got != "one two three..." {
		t.Errorf("Title = %q", got)
	}
	if got := Title("ünïcödé ünïcödé ünïcödé", 10); got != "ünïcödé..." {
		t.Errorf("Title = %q", got)
	}
}

func TestPaths(t *testing.T) {
	for _, s := range []string{"~/x", "a/b", `a\b`, `C:x`, "./x"} {
		if !IsPath(s) {
			t.Errorf("IsPath(%q) = false", s)
		}
	}
	for _, s := range []string{"trip", "Trip plans", "3", "notes.json"} {
		if IsPath(s) {
			t.Errorf("IsPath(%q) = true", s)
		}
	}
	home := filepath.FromSlash("/home/jared")
	cases := map[string]string{
		"~/chats/trip":       filepath.Join(home, "chats", "trip.json"),
		`"/media/usb/a.txt"`: filepath.FromSlash("/media/usb/a.txt"),
		"./b":                "b.json",
	}
	for in, want := range cases {
		got, err := ExpandPath(in, home)
		if err != nil || got != want {
			t.Errorf("ExpandPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"~", "~/", "a/", ""} {
		if got, err := ExpandPath(in, home); err == nil {
			t.Errorf("ExpandPath(%q) = %q, want an error", in, got)
		}
	}
	if _, err := ExpandPath("~/x", ""); err == nil {
		t.Error("~ with no home folder accepted")
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Trip Plans.json"), []byte("{}"), 0o600)
	if p, ok := Find(dir, "trip plans.json"); !ok || filepath.Base(p) != "Trip Plans.json" {
		t.Errorf("Find = %q, %v", p, ok)
	}
	if p, ok := Find(dir, "other.json"); ok || p != filepath.Join(dir, "other.json") {
		t.Errorf("Find(other) = %q, %v", p, ok)
	}
	if _, ok := Find(filepath.Join(dir, "none"), "x.json"); ok {
		t.Error("found a file in a missing folder")
	}
}
