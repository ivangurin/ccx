//go:build !windows

package switcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// pidAlive — signal 0 probe: nil or EPERM means the pid exists (EPERM:
// another user's process), ESRCH means it is gone.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

// ownsCCX — the pid still runs a binary with our own name (ps comm). The
// signal ladder must never fire on a reused pid from a stale pidfile.
func ownsCCX(pid int) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output() //nolint:gosec // read-only query
	if err != nil {
		return false
	}
	comm := strings.TrimSpace(string(out))
	base := filepath.Base(os.Args[0])

	return comm == base || strings.HasSuffix(comm, string(filepath.Separator)+base)
}

// hardKill — SIGKILL for a daemon that overran its own drain budget.
func hardKill(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) } //nolint:gosec // our own overran daemon

// escalateStop — escalation: signals by the pidfile (a missing/garbage
// pidfile is best-effort — nothing to signal, fall through to the final
// wait). The pid's identity is verified first: a stale pidfile whose pid
// was reused must not get an innocent process killed.
func (d *HTTPDaemon) escalateStop(ctx context.Context, base string) error {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if pid, ok := d.readPid(); ok && ownsCCX(pid) {
			_ = syscall.Kill(pid, sig) //nolint:gosec // our own daemon process
		}
		wait := termWait
		if sig == syscall.SIGKILL {
			wait = killWait
		}
		if d.waitPortClosed(ctx, base, wait) {
			return nil
		}
	}

	return fmt.Errorf("the daemon is still responding (logs: %s/daemon-*.log)", d.cfg.LogDir())
}
