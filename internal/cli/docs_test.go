package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// These tests keep the user guides in step with the program.

const repoRoot = "../.."

func readDoc(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func TestDocsListEveryChatCommand(t *testing.T) {
	doc := readDoc(t, "docs/CHAT.md")
	for _, sc := range slashCommands() {
		if !regexp.MustCompile("(?m)^\\| `/" + sc.name + "[ `]").MatchString(doc) {
			t.Errorf("docs/CHAT.md has no table row for /%s", sc.name)
		}
	}
}

// Every /command the getting started guide mentions must exist, and so must
// every 'featherlight <command>'.
func TestGettingStartedCommandsExist(t *testing.T) {
	doc := readDoc(t, "docs/GETTING_STARTED.md")
	for _, m := range regexp.MustCompile("`/([a-z]+)").FindAllStringSubmatch(doc, -1) {
		if _, ok := findSlash(m[1]); !ok && "/"+m[1] != pasteSend && "/"+m[1] != pasteCancel {
			t.Errorf("the guide mentions /%s, which doesn't exist", m[1])
		}
	}
	for _, m := range regexp.MustCompile("(?m)(?:^|`|/|\\\\)featherlight ([a-z]+)").FindAllStringSubmatch(doc, -1) {
		if _, ok := lookup(m[1]); !ok {
			t.Errorf("the guide mentions 'featherlight %s', which doesn't exist", m[1])
		}
	}
}

// The help must fit the 80 columns of an old console without wrapping.
func TestHelpFitsOldConsole(t *testing.T) {
	s := newAskEnv(t)
	_, chatHelp, _ := s.chat(true, "/help\r"+keyCtrlD)
	_, cliHelp, _ := run("help")
	for _, l := range strings.Split(chatHelp+cliHelp, "\n") {
		if strings.HasPrefix(l, "  ") && len(l) > 79 {
			t.Errorf("%d columns: %s", len(l), l)
		}
	}
}

var (
	mdLink    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	mdHeading = regexp.MustCompile(`(?m)^#+ (.+)$`)
	mdFence   = regexp.MustCompile("(?ms)^\\s*```.*?^\\s*```")
)

// anchors returns the link targets GitHub makes for the headings of doc.
func anchors(doc string) map[string]bool {
	out := map[string]bool{}
	for _, m := range mdHeading.FindAllStringSubmatch(mdFence.ReplaceAllString(doc, ""), -1) {
		out[strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
				return unicode.ToLower(r)
			}
			return -1
		}, m[1])] = true
	}
	return out
}

func TestDocLinksWork(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(repoRoot, "*.md"))
	more, _ := filepath.Glob(filepath.Join(repoRoot, "docs", "*.md"))
	releases, _ := filepath.Glob(filepath.Join(repoRoot, "docs", "releases", "*.md"))
	files = append(append(files, more...), releases...)
	if len(files) < 15 {
		t.Fatalf("only found %d documents", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc := string(b)
		for _, m := range mdLink.FindAllStringSubmatch(mdFence.ReplaceAllString(doc, ""), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path, frag := target, ""
			if i := strings.IndexByte(target, '#'); i >= 0 {
				path, frag = target[:i], target[i+1:]
			}
			linked := doc
			if path != "" {
				p := filepath.Join(filepath.Dir(f), filepath.FromSlash(path))
				fi, err := os.Stat(p)
				if err != nil {
					t.Errorf("%s links to %s, which doesn't exist", f, target)
					continue
				}
				if fi.IsDir() || frag == "" {
					continue
				}
				lb, _ := os.ReadFile(p)
				linked = string(lb)
			}
			if frag != "" && !anchors(linked)[frag] {
				t.Errorf("%s links to %s: no such heading", f, target)
			}
		}
	}
}
