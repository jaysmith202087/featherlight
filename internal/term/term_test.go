package term

import (
	"errors"
	"os"
	"testing"
)

func TestNilFile(t *testing.T) {
	if IsTerminal(nil) {
		t.Error("IsTerminal(nil) = true")
	}
	if _, err := EchoOff(nil); !errors.Is(err, ErrNotTerminal) {
		t.Errorf("EchoOff(nil) err = %v; want ErrNotTerminal", err)
	}
}

func TestPipeIsNotTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if IsTerminal(r) {
		t.Error("pipe reported as terminal")
	}
	if _, err := EchoOff(r); err == nil {
		t.Error("EchoOff on a pipe succeeded")
	}
}

func TestRegularFileIsNotTerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Error("regular file reported as terminal")
	}
	if _, err := EchoOff(f); err == nil {
		t.Error("EchoOff on a regular file succeeded")
	}
}

func TestMakeRawRefusesNonTerminals(t *testing.T) {
	if _, err := MakeRaw(nil); !errors.Is(err, ErrNotTerminal) {
		t.Errorf("MakeRaw(nil) err = %v; want ErrNotTerminal", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, err := MakeRaw(r); err == nil {
		t.Error("MakeRaw on a pipe succeeded")
	}
	if Width(r) != 0 {
		t.Error("Width of a pipe isn't 0")
	}
}

func TestEnableANSIRefusesNonTerminals(t *testing.T) {
	if _, err := EnableANSI(nil); !errors.Is(err, ErrNotTerminal) {
		t.Errorf("EnableANSI(nil) err = %v", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, err := EnableANSI(w); err == nil {
		t.Error("EnableANSI on a pipe succeeded")
	}
	if CanShow(nil) != nil || CanShow(w) != nil {
		t.Error("CanShow of a non-terminal should be nil")
	}
}

func TestClearRefusesNonTerminals(t *testing.T) {
	if err := Clear(nil); err != ErrNotTerminal {
		t.Errorf("Clear(nil) = %v", err)
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Clear(f); err != ErrNotTerminal {
		t.Errorf("Clear(file) = %v", err)
	}
	if fi, _ := f.Stat(); fi.Size() != 0 {
		t.Errorf("Clear wrote %d bytes to a file", fi.Size())
	}
}
