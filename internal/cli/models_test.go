package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/models"
)

// runModelsCmd runs "featherlight models <args>" in s's environment.
func (s *setupEnv) models(stdin string, args ...string) (int, string, string) {
	var out, errb strings.Builder
	code := RunEnv(Env{
		Args:   append([]string{"models"}, args...),
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:    func(k string) string { return s.env[k] },
		NewClient: s.api.client,
		Now:       func() time.Time { return testNow },
	})
	return code, out.String(), errb.String()
}

func (s *setupEnv) withKey(t *testing.T, key string) {
	t.Helper()
	if code, _, errOut := s.run(key+"\n", "--key-stdin"); code != ExitOK {
		t.Fatalf("saving key: %s", errOut)
	}
}

func (s *setupEnv) chosenModel(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	var c config.Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c.Model
}

func TestModelsListFetchesThenCaches(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	code, out, errOut := s.models("")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	noLeak(t, out, errOut)
	for _, want := range []string{
		"Models (Anthropic API, fetched 2026-12-18)",
		"1  Claude Opus 4.5",
		"* 2  Claude Haiku 4.5   claude-haiku-4-5-20251001   fastest, lowest cost, default",
		"most capable, highest cost",
		"* = in use",
		"featherlight models use",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if s.api.callCount() != 1 {
		t.Errorf("calls = %d", s.api.callCount())
	}
	if _, err := os.Stat(filepath.Join(s.dir, models.CacheFile)); err != nil {
		t.Errorf("cache not written: %v", err)
	}
	// Second run: from the cache, no network.
	_, out, _ = s.models("")
	if !strings.Contains(out, "saved list") || s.api.callCount() != 1 {
		t.Errorf("second run should use the cache (calls %d):\n%s", s.api.callCount(), out)
	}
	// --refresh goes back to the API.
	s.models("", "--refresh")
	if s.api.callCount() != 2 {
		t.Errorf("--refresh: calls = %d", s.api.callCount())
	}
}

func TestModelsListWithoutKey(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.models("")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "built-in list") || !strings.Contains(out, models.FallbackDefault) {
		t.Errorf("out:\n%s", out)
	}
	if !strings.Contains(errOut, "featherlight setup") {
		t.Errorf("should point to setup:\n%s", errOut)
	}
	if s.api.callCount() != 0 {
		t.Error("no key: must not call the API")
	}
}

func TestModelsListOffline(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	s.api.down = true
	code, out, errOut := s.models("")
	if code != ExitOK || !strings.Contains(out, "built-in list") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(errOut, "Couldn't fetch the model list") {
		t.Errorf("stderr:\n%s", errOut)
	}
	noLeak(t, out, errOut)
}

func TestModelsListBadKey(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, "sk-ant-api03-REJECTREJECTREJECTREJECT-9999")
	_, _, errOut := s.models("")
	if !strings.Contains(errOut, "not accepted") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

func TestModelsUse(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	cases := map[string]string{
		"sonnet":                    "claude-sonnet-4-5-20250929",
		"1":                         "claude-opus-4-5-20251101",
		"Claude Opus 4.1":           "claude-opus-4-1-20250805",
		"claude-3-5-haiku-20241022": "claude-3-5-haiku-20241022",
	}
	for q, want := range cases {
		args := append([]string{"use"}, strings.Fields(q)...)
		code, out, errOut := s.models("", args...)
		if code != ExitOK || s.chosenModel(t) != want {
			t.Errorf("use %q: exit %d, saved %q\n%s%s", q, code, s.chosenModel(t), out, errOut)
		}
		if !strings.Contains(out, "Now using") {
			t.Errorf("use %q: %s", q, out)
		}
	}
	if _, out, _ := s.models("", "use", "opus"); !strings.Contains(out, "most expensive") {
		t.Errorf("opus should carry a cost note:\n%s", out)
	}
	// The list marks the chosen model.
	if _, out, _ := s.models(""); !strings.Contains(out, "* 1  Claude Opus 4.5") {
		t.Errorf("list should mark the chosen model:\n%s", out)
	}
}

func TestModelsUseRejectsUnknown(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	s.models("", "use", "haiku")
	for _, q := range []string{"gpt-4", "99", "4-5"} {
		code, _, errOut := s.models("", "use", q)
		if code != ExitError || !strings.Contains(errOut, "featherlight models") {
			t.Errorf("use %q: exit %d\n%s", q, code, errOut)
		}
	}
	if got := s.chosenModel(t); got != "claude-haiku-4-5-20251001" {
		t.Errorf("a failed 'use' changed the model to %q", got)
	}
}

func TestModelsUseOfflineTrustsFullID(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	s.api.down = true
	code, _, errOut := s.models("", "use", "claude-sonnet-9-9")
	if code != ExitOK || s.chosenModel(t) != "claude-sonnet-9-9" || !strings.Contains(errOut, "couldn't check") {
		t.Errorf("exit %d, model %q\n%s", code, s.chosenModel(t), errOut)
	}
	if code, _, _ := s.models("", "use", "something"); code != ExitError {
		t.Error("offline: a non-ID should still be refused")
	}
}

func TestModelsReset(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	s.models("", "use", "opus")
	code, out, _ := s.models("", "reset")
	if code != ExitOK || s.chosenModel(t) != "" || !strings.Contains(out, "claude-haiku-4-5-20251001") {
		t.Errorf("exit %d, model %q\n%s", code, s.chosenModel(t), out)
	}
}

func TestModelsPick(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	code, out, _ := s.models("nope\n3\n", "pick")
	if code != ExitOK || s.chosenModel(t) != "claude-sonnet-4-5-20250929" {
		t.Fatalf("exit %d, model %q\n%s", code, s.chosenModel(t), out)
	}
	if !strings.Contains(out, `no model matches "nope"`) {
		t.Errorf("bad answer not explained:\n%s", out)
	}
	// Enter keeps the current model.
	code, out, _ = s.models("\n", "pick")
	if code != ExitOK || s.chosenModel(t) != "claude-sonnet-4-5-20250929" || !strings.Contains(out, "Kept") {
		t.Errorf("enter: exit %d\n%s", code, out)
	}
	// Three bad answers give up without changing anything.
	code, _, _ = s.models("x\ny\nz\n2\n", "pick")
	if code != ExitError || s.chosenModel(t) != "claude-sonnet-4-5-20250929" {
		t.Errorf("give up: exit %d, model %q", code, s.chosenModel(t))
	}
	// Flags may follow the sub-command.
	if code, _, _ := s.models("1\n", "pick", "--refresh"); code != ExitOK || s.chosenModel(t) != "claude-opus-4-5-20251101" {
		t.Errorf("pick --refresh: exit %d", code)
	}
}

func TestModelsUsage(t *testing.T) {
	s := newSetupEnv(t)
	for _, args := range [][]string{{"use"}, {"sonnet"}, {"list", "x"}, {"pick", "x"}, {"reset", "x"}, {"--nope"}} {
		if code, _, _ := s.models("", args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, errOut := s.models("", "--help"); code != ExitOK || !strings.Contains(errOut, "models use") {
		t.Errorf("--help: %d\n%s", code, errOut)
	}
	if s.api.callCount() != 0 {
		t.Error("usage errors must not call the API")
	}
}

func TestModelsMarksRetiredChoice(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	os.WriteFile(filepath.Join(s.dir, config.ConfigFileName), []byte(`{"version":1,"model":"claude-2.1"}`), 0o600)
	_, out, _ := s.models("")
	if !strings.Contains(out, "In use: claude-2.1") || !strings.Contains(out, "retired") {
		t.Errorf("out:\n%s", out)
	}
}

func TestHelpListsModels(t *testing.T) {
	code, out, _ := run("help")
	if code != ExitOK || !strings.Contains(out, "models") {
		t.Errorf("help:\n%s", out)
	}
}
