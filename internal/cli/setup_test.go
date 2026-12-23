package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/config"
	"github.com/jaysmith202087/featherlight/internal/models"
)

const (
	key1 = "sk-ant-api03-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA-1111"
	key2 = "sk-ant-api03-BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB-2222"
)

type setupEnv struct {
	dir string
	env map[string]string
	api *fakeAPI
}

func newSetupEnv(t *testing.T) *setupEnv {
	dir := filepath.Join(t.TempDir(), "home")
	return &setupEnv{dir: dir, env: map[string]string{config.EnvHome: dir}, api: newFakeAPI(t)}
}

func (s *setupEnv) run(stdin string, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = RunEnv(Env{
		Args:   append([]string{"setup"}, args...),
		Stdin:  strings.NewReader(stdin),
		Stdout: &out, Stderr: &errb,
		Getenv:    func(k string) string { return s.env[k] },
		NewClient: s.api.client,
		Now:       func() time.Time { return testNow },
	})
	return code, out.String(), errb.String()
}

func (s *setupEnv) savedKey(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, config.KeyFileName))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// noLeak fails if a full key appears in any output.
func noLeak(t *testing.T, outs ...string) {
	t.Helper()
	for _, o := range outs {
		for _, k := range []string{key1, key2, "AAAAAAAAAAAA", "BBBBBBBBBBBB"} {
			if strings.Contains(o, k) {
				t.Fatalf("key leaked into output:\n%s", o)
			}
		}
	}
}

func TestSetupWizardSavesKey(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.run(key1 + "\n")
	if code != ExitOK {
		t.Fatalf("exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	noLeak(t, out, errOut)
	if got := s.savedKey(t); got != key1 {
		t.Errorf("saved %q", got)
	}
	for _, want := range []string{s.dir, "console.anthropic.com", "sk-ant-...1111", "all set"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, config.ConfigFileName)); err != nil {
		t.Errorf("config.json not written: %v", err)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(s.dir, config.KeyFileName))
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("key file mode %v", fi.Mode().Perm())
		}
		if !strings.Contains(out, "only your user account can read it") {
			t.Errorf("no privacy note:\n%s", out)
		}
	}
}

func TestSetupWizardRetriesBadKey(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.run("\nnot a key at all\n" + key1 + "\n")
	if code != ExitOK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "No key was entered") || !strings.Contains(out, "spaces") {
		t.Errorf("missing explanations:\n%s", out)
	}
	if s.savedKey(t) != key1 {
		t.Error("key not saved after retries")
	}
}

func TestSetupWizardGivesUp(t *testing.T) {
	s := newSetupEnv(t)
	code, _, errOut := s.run("a\nb\nc\n" + key1 + "\n")
	if code != ExitError || !strings.Contains(errOut, "No key was saved") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if s.savedKey(t) != "" {
		t.Error("saved a key after giving up")
	}
	if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
		t.Error("created the settings folder though nothing was saved")
	}
}

func TestSetupWizardCancelOnEOF(t *testing.T) {
	s := newSetupEnv(t)
	code, _, errOut := s.run("")
	if code != ExitError || !strings.Contains(errOut, "cancelled") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestSetupWizardForeignKey(t *testing.T) {
	other := "sk-proj-abcdefghijklmnopqrstuvwxyz0123"
	s := newSetupEnv(t)
	// Refuse the foreign key, then give a real one.
	code, out, _ := s.run(other + "\nn\n" + key1 + "\n")
	if code != ExitOK || !strings.Contains(out, "different service") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if s.savedKey(t) != key1 {
		t.Error("wrong key saved")
	}
	// Accept it on purpose.
	s = newSetupEnv(t)
	code, _, _ = s.run(other + "\ny\n")
	if code != ExitOK || s.savedKey(t) != other {
		t.Fatalf("exit %d, saved %q", code, s.savedKey(t))
	}
}

func TestSetupWizardKeepOrReplace(t *testing.T) {
	s := newSetupEnv(t)
	if code, _, _ := s.run(key1 + "\n"); code != ExitOK {
		t.Fatal("first setup failed")
	}
	// Enter keeps the old key (default is No).
	code, out, errOut := s.run("\n")
	if code != ExitOK || !strings.Contains(out, "Kept your saved key") {
		t.Fatalf("keep: exit %d\n%s\n%s", code, out, errOut)
	}
	noLeak(t, out, errOut)
	if s.savedKey(t) != key1 {
		t.Error("key changed after answering No")
	}
	// An unclear answer is asked again; then yes replaces.
	code, out, _ = s.run("maybe\ny\n" + key2 + "\n")
	if code != ExitOK || !strings.Contains(out, "answer y or n") {
		t.Fatalf("replace: exit %d\n%s", code, out)
	}
	if s.savedKey(t) != key2 {
		t.Error("key not replaced")
	}
}

func TestSetupWizardNotesEnvKey(t *testing.T) {
	s := newSetupEnv(t)
	s.env[config.EnvAPIKey] = key2
	code, out, errOut := s.run(key1 + "\n")
	if code != ExitOK {
		t.Fatal(errOut)
	}
	noLeak(t, out, errOut)
	if strings.Count(out, config.EnvAPIKey) < 2 {
		t.Errorf("env override not explained:\n%s", out)
	}
}

func TestSetupKeyStdin(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.run("  "+key1+"\r\n", "--key-stdin")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	noLeak(t, out, errOut)
	if s.savedKey(t) != key1 {
		t.Error("key not saved")
	}
	code, _, errOut = s.run("garbage", "--key-stdin")
	if code != ExitError || errOut == "" {
		t.Fatalf("bad key: exit %d, %q", code, errOut)
	}
	if s.savedKey(t) != key1 {
		t.Error("bad key replaced the good one")
	}
}

func TestSetupShow(t *testing.T) {
	s := newSetupEnv(t)
	code, out, _ := s.run("", "--show")
	if code != ExitOK || !strings.Contains(out, "not set") || !strings.Contains(out, "not created yet") {
		t.Fatalf("empty show: %d\n%s", code, out)
	}
	s.run(key1+"\n", "--key-stdin")
	code, out, errOut := s.run("", "--show")
	if code != ExitOK || !strings.Contains(out, "sk-ant-...1111") || !strings.Contains(out, "saved key file") {
		t.Fatalf("show: %d\n%s", code, out)
	}
	if !strings.Contains(out, "1024 tokens") || !strings.Contains(out, "default") {
		t.Errorf("settings missing:\n%s", out)
	}
	if !strings.Contains(out, "Saved chats:     "+filepath.Join(s.dir, "chats")) {
		t.Errorf("chats folder missing:\n%s", out)
	}
	noLeak(t, out, errOut)

	s.env[config.EnvAPIKey] = key2
	_, out, errOut = s.run("", "--show")
	if !strings.Contains(out, "sk-ant-...2222") || !strings.Contains(out, "is not used while") {
		t.Errorf("env show:\n%s", out)
	}
	noLeak(t, out, errOut)
}

func TestSetupShowDamagedSettings(t *testing.T) {
	s := newSetupEnv(t)
	os.MkdirAll(s.dir, 0o700)
	os.WriteFile(filepath.Join(s.dir, config.ConfigFileName), []byte("{"), 0o600)
	code, out, _ := s.run("", "--show")
	if code != ExitError || !strings.Contains(out, "damaged") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

func TestSetupRepairsDamagedSettings(t *testing.T) {
	s := newSetupEnv(t)
	os.MkdirAll(s.dir, 0o700)
	cfgPath := filepath.Join(s.dir, config.ConfigFileName)
	os.WriteFile(cfgPath, []byte("{"), 0o600)
	code, _, errOut := s.run(key1+"\n", "--key-stdin")
	if code != ExitOK || !strings.Contains(errOut, ".broken") {
		t.Fatalf("exit %d, %q", code, errOut)
	}
	if b, _ := os.ReadFile(cfgPath + ".broken"); string(b) != "{" {
		t.Error("damaged file not kept")
	}
	if _, err := (&config.Store{Dir: s.dir}).Load(); err != nil {
		t.Errorf("new settings unreadable: %v", err)
	}
}

func TestSetupKeepsExistingSettings(t *testing.T) {
	s := newSetupEnv(t)
	st := &config.Store{Dir: s.dir}
	if err := st.Save(config.Config{Model: "my-model", MaxTokens: 77}); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := s.run(key1+"\n", "--key-stdin"); code != ExitOK {
		t.Fatal("setup failed")
	}
	c, _ := st.Load()
	if c.Model != "my-model" || c.MaxTokens != 77 {
		t.Errorf("settings overwritten: %+v", c)
	}
}

func TestSetupForget(t *testing.T) {
	s := newSetupEnv(t)
	code, out, _ := s.run("", "--forget-key")
	if code != ExitOK || !strings.Contains(out, "No saved API key") {
		t.Fatalf("%d %s", code, out)
	}
	s.run(key1+"\n", "--key-stdin")
	s.env[config.EnvAPIKey] = key2
	code, out, _ = s.run("", "--forget-key")
	if code != ExitOK || !strings.Contains(out, "Deleted") || !strings.Contains(out, "still set") {
		t.Fatalf("%d %s", code, out)
	}
	if s.savedKey(t) != "" {
		t.Error("key still saved")
	}
}

func TestSetupUsageErrors(t *testing.T) {
	s := newSetupEnv(t)
	for _, args := range [][]string{
		{"--show", "--forget-key"},
		{"--nope"},
		{"extra"},
	} {
		if code, _, _ := s.run("", args...); code != ExitUsage {
			t.Errorf("%v: exit %d; want %d", args, code, ExitUsage)
		}
	}
	// A key on the command line is refused with advice, and not echoed.
	code, out, errOut := s.run("", key1)
	if code != ExitUsage || !strings.Contains(errOut, "shell history") {
		t.Errorf("key arg: %d %q", code, errOut)
	}
	noLeak(t, out, errOut)
	if s.savedKey(t) != "" {
		t.Error("key from the command line was saved")
	}
	if code, _, errOut := s.run("", "--help"); code != ExitOK || !strings.Contains(errOut, "--key-stdin") {
		t.Errorf("--help: %d %q", code, errOut)
	}
}

func TestSetupNoSettingsFolder(t *testing.T) {
	var out, errb bytes.Buffer
	code := RunEnv(Env{Args: []string{"setup", "--show"}, Stdout: &out, Stderr: &errb,
		Getenv: func(string) string { return "" }})
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if code != ExitError || !strings.Contains(errb.String(), config.EnvHome) {
			t.Errorf("exit %d, %q", code, errb.String())
		}
	}
}

func TestSetupWizardChecksKeyAndPicksModel(t *testing.T) {
	s := newSetupEnv(t)
	code, out, errOut := s.run(key1 + "\nsonnet\n")
	if code != ExitOK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	noLeak(t, out, errOut)
	for _, want := range []string{"The key works. It can use 5 models.", "The default, claude-haiku-4-5-20251001", "Now using Claude Sonnet 4.5", "all set"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if got := s.chosenModel(t); got != "claude-sonnet-4-5-20250929" {
		t.Errorf("model = %q", got)
	}
	if s.api.keys[0] != key1 {
		t.Error("the key checked was not the one typed")
	}
	// The list was cached, so 'models' needs no network call now.
	s.models("")
	if s.api.callCount() != 1 {
		t.Errorf("calls = %d", s.api.callCount())
	}
}

func TestSetupWizardEnterKeepsDefaultModel(t *testing.T) {
	s := newSetupEnv(t)
	code, out, _ := s.run(key1 + "\n\n")
	if code != ExitOK || s.chosenModel(t) != "" || !strings.Contains(out, "Kept claude-haiku-4-5-20251001") {
		t.Errorf("exit %d, model %q\n%s", code, s.chosenModel(t), out)
	}
}

func TestSetupWizardRejectedKeyIsNotSaved(t *testing.T) {
	s := newSetupEnv(t)
	bad := "sk-ant-api03-REJECTREJECTREJECTREJECTREJECT-0000"
	code, out, errOut := s.run(bad + "\n" + key1 + "\n\n")
	if code != ExitOK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "didn't accept this key") || !strings.Contains(out, "not saved") {
		t.Errorf("rejection not explained:\n%s", out)
	}
	if strings.Contains(out+errOut, "REJECTREJECT") {
		t.Error("rejected key echoed")
	}
	if got := s.savedKey(t); got != key1 {
		t.Errorf("saved %q", got)
	}
	// Three rejected keys: nothing saved.
	s2 := newSetupEnv(t)
	code, _, _ = s2.run(strings.Repeat(bad+"\n", 3))
	if code != ExitError || s2.savedKey(t) != "" {
		t.Errorf("three rejections: exit %d, saved %q", code, s2.savedKey(t))
	}
}

func TestSetupWizardOfflineStillSaves(t *testing.T) {
	s := newSetupEnv(t)
	s.api.down = true
	code, out, errOut := s.run(key1 + "\n")
	if code != ExitOK || s.savedKey(t) != key1 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "Couldn't check the key") || !strings.Contains(out, "saved anyway") {
		t.Errorf("out:\n%s", out)
	}
	if strings.Contains(out, "Pick a number") {
		t.Error("no model list offline, so no picker")
	}
	noLeak(t, out, errOut)
}

func TestSetupWizardOverloadedStillSaves(t *testing.T) {
	s := newSetupEnv(t)
	s.api.status = 529
	code, out, _ := s.run(key1 + "\n")
	if code != ExitOK || s.savedKey(t) != key1 || !strings.Contains(out, "busy") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestSetupKeyStdinMakesNoNetworkCall(t *testing.T) {
	s := newSetupEnv(t)
	s.withKey(t, key1)
	if s.api.callCount() != 0 {
		t.Error("--key-stdin is for scripts and must work offline without a check")
	}
}

func TestSetupShowNamesDefaultModel(t *testing.T) {
	s := newSetupEnv(t)
	_, out, _ := s.run("", "--show")
	if !strings.Contains(out, "Model:           "+models.FallbackDefault+" (Featherlight's default)") {
		t.Errorf("out:\n%s", out)
	}
}
