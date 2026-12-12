package toolchain

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	tests := []struct {
		in   string
		want Version
		bad  bool
	}{
		{in: "1.20.14", want: Version{1, 20, 14, ""}},
		{in: "go1.20.14", want: Version{1, 20, 14, ""}},
		{in: "go1.27.5", want: Version{1, 27, 5, ""}},
		{in: "go1.24rc1", want: Version{1, 24, -1, "rc1"}},
		{in: "go1.26beta2", want: Version{1, 26, -1, "beta2"}},
		{in: "1.21", want: Version{1, 21, -1, ""}},
		{in: "go1.24.7 X:boringcrypto", want: Version{1, 24, 7, ""}},
		{in: "  go1.20.1\n", want: Version{1, 20, 1, ""}},
		{in: "", bad: true},
		{in: "go", bad: true},
		{in: "1", bad: true},
		{in: "1.x.3", bad: true},
		{in: "1.20.", bad: true},
		{in: "1.20.3.4", bad: true},
		{in: "go1.24foo", bad: true},
		{in: "devel +abc", bad: true},
	}
	for _, tt := range tests {
		got, err := ParseVersion(tt.in)
		if tt.bad {
			if err == nil {
				t.Errorf("ParseVersion(%q) = %+v, want error", tt.in, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseVersion(%q) = %+v, %v; want %+v", tt.in, got, err, tt.want)
		}
	}
}

func TestVersionLess(t *testing.T) {
	order := []string{"1.19.13", "1.20rc1", "1.20rc2", "1.20", "1.20.1", "1.20.14", "1.21beta1", "1.21rc1", "1.21.0", "1.27.5", "2.0.0"}
	for i := range order {
		for j := range order {
			a, _ := ParseVersion(order[i])
			b, _ := ParseVersion(order[j])
			want := i < j
			if (order[i] == "1.20" && order[j] == "1.20.1") || (order[i] == "1.21rc1" && order[j] == "1.21.0") {
				want = true
			}
			if got := a.Less(b); got != want {
				t.Errorf("%s < %s = %v, want %v", order[i], order[j], got, want)
			}
		}
	}
	// 1.21 and 1.21.0 are the same release.
	a, _ := ParseVersion("1.21")
	b, _ := ParseVersion("1.21.0")
	if a.Less(b) || b.Less(a) {
		t.Error("1.21 and 1.21.0 should compare equal")
	}
}

func TestFlavorOf(t *testing.T) {
	for in, want := range map[string]Flavor{
		"go1.20.14": Legacy,
		"go1.19":    Legacy,
		"go1.20rc1": Legacy,
		"go1.21.0":  Modern,
		"go1.27.5":  Modern,
	} {
		got, ok := FlavorOf(in)
		if !ok || got != want {
			t.Errorf("FlavorOf(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := FlavorOf("devel"); ok {
		t.Error("FlavorOf(devel) should fail")
	}
}

func TestParsePins(t *testing.T) {
	good := "# comment\n\nGO_LEGACY_VERSION=1.20.14\n  GO_MODERN_VERSION = 1.27.5  \n"
	p, err := ParsePins(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if p != (Pins{Legacy: "1.20.14", Modern: "1.27.5"}) {
		t.Fatalf("got %+v", p)
	}
	if p.For(Legacy) != "1.20.14" || p.For(Modern) != "1.27.5" {
		t.Errorf("For: %q %q", p.For(Legacy), p.For(Modern))
	}

	bad := map[string]string{
		"missing modern":   "GO_LEGACY_VERSION=1.20.14\n",
		"missing legacy":   "GO_MODERN_VERSION=1.27.5\n",
		"legacy too new":   "GO_LEGACY_VERSION=1.21.13\nGO_MODERN_VERSION=1.27.5\n",
		"legacy too old":   "GO_LEGACY_VERSION=1.19.13\nGO_MODERN_VERSION=1.27.5\n",
		"legacy no patch":  "GO_LEGACY_VERSION=1.20\nGO_MODERN_VERSION=1.27.5\n",
		"modern not newer": "GO_LEGACY_VERSION=1.20.14\nGO_MODERN_VERSION=1.20.14\n",
		"modern rc":        "GO_LEGACY_VERSION=1.20.14\nGO_MODERN_VERSION=1.28rc1\n",
		"unknown key":      "GO_LEGACY_VERSION=1.20.14\nGO_MODERN_VERSION=1.27.5\nGOFLAGS=-x\n",
		"not key value":    "GO_LEGACY_VERSION 1.20.14\n",
		"garbage version":  "GO_LEGACY_VERSION=latest\nGO_MODERN_VERSION=1.27.5\n",
	}
	for name, in := range bad {
		if _, err := ParsePins(strings.NewReader(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestTargets(t *testing.T) {
	seen := map[string]bool{}
	for _, tg := range Targets() {
		key := tg.Platform() + "/" + string(tg.Flavor)
		if seen[key] {
			t.Errorf("duplicate target %s", key)
		}
		seen[key] = true
		if tg.Systems == "" {
			t.Errorf("%s has no Systems text", key)
		}
		if tg.Flavor != Legacy && tg.Flavor != Modern {
			t.Errorf("%s has bad flavor", key)
		}
		got, ok := Lookup(tg.OS, tg.Arch, tg.Flavor)
		if !ok || !reflect.DeepEqual(got, tg) {
			t.Errorf("Lookup(%s) = %+v, %v", key, got, ok)
		}
	}
	// The build rules require these platforms on every change.
	wantModern := []string{"darwin/amd64", "darwin/arm64", "linux/386", "linux/amd64", "linux/arm", "linux/arm64", "windows/386", "windows/amd64"}
	if got := Platforms(TargetsFor(Modern)); !reflect.DeepEqual(got, wantModern) {
		t.Errorf("modern platforms = %v, want %v", got, wantModern)
	}
	for _, p := range []string{"windows/386", "windows/amd64", "darwin/amd64"} {
		parts := strings.SplitN(p, "/", 2)
		if _, ok := Lookup(parts[0], parts[1], Legacy); !ok {
			t.Errorf("missing legacy target %s", p)
		}
	}
	for _, tg := range TargetsFor(Legacy) {
		if tg.OS == "linux" {
			t.Errorf("Linux needs no legacy build (modern Go supports kernel 3.2+): %s", tg.Platform())
		}
	}
	if _, ok := Lookup("plan9", "386", Modern); ok {
		t.Error("Lookup found a target that doesn't exist")
	}
}

func TestBinaryName(t *testing.T) {
	for _, tt := range []struct {
		os, arch string
		f        Flavor
		want     string
	}{
		{"windows", "386", Legacy, "featherlight-windows-386-legacy.exe"},
		{"windows", "amd64", Modern, "featherlight-windows-amd64.exe"},
		{"darwin", "amd64", Legacy, "featherlight-darwin-amd64-legacy"},
		{"linux", "arm", Modern, "featherlight-linux-arm"},
	} {
		tg, ok := Lookup(tt.os, tt.arch, tt.f)
		if !ok {
			t.Fatalf("no target %s/%s %s", tt.os, tt.arch, tt.f)
		}
		if got := tg.BinaryName(); got != tt.want {
			t.Errorf("BinaryName = %q, want %q", got, tt.want)
		}
	}
}

func TestArchEnv(t *testing.T) {
	for _, tg := range Targets() {
		env := strings.Join(tg.Env, " ")
		switch tg.Arch {
		case "386":
			if env != "GO386=softfloat" {
				t.Errorf("%s %s: Env = %q, want GO386=softfloat", tg.Platform(), tg.Flavor, env)
			}
		case "arm":
			if env != "GOARM=6" {
				t.Errorf("%s: Env = %q, want GOARM=6", tg.Platform(), env)
			}
		default:
			if env != "" {
				t.Errorf("%s: unexpected Env %q", tg.Platform(), env)
			}
		}
	}
}
