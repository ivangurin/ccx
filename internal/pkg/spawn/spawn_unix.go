//go:build !windows

package spawn

import (
	"os/exec"
	"syscall"
)

// detachCmd gives the child its own session (Setsid — terminal death
// doesn't kill it).
func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // detach from the terminal group
}
