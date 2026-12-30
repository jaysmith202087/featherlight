//go:build !windows

package web

import (
	"os/exec"
	"syscall"
)

// detach puts the browser in its own process group, so Ctrl-C in our
// terminal doesn't close it too.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
