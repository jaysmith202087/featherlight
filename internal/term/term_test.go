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
