package web

import "os/exec"

// detach does nothing on Windows: browsers have no console, so Ctrl-C in
// ours doesn't reach them.
func detach(*exec.Cmd) {}
