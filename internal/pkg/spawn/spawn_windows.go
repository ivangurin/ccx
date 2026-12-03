//go:build windows

package spawn

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detachCmd detaches the child: no console at all (DETACHED_PROCESS), a
// separate Ctrl-C group (CREATE_NEW_PROCESS_GROUP); stdout/stderr stay the
// log-file redirect from the portable body.
func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
}
