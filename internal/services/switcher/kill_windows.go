//go:build windows

package switcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// pidAlive — OpenProcess probe: a live pid answers; ERROR_ACCESS_DENIED
// means it exists but is foreign/protected (the EPERM branch's twin). A
// gone pid answers ERROR_INVALID_PARAMETER.
func pidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // pid from our own pidfile
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	_ = windows.CloseHandle(h)

	return true
}

// ownsCCX — the pid still runs a binary with our own name: the process
// image path's basename against our own (EqualFold — windows names are
// case-insensitive), basename granularity matching the unix ps comm check
// (a daemon started from a moved copy of ccx.exe stays stoppable). The
// kill ladder must never fire on a reused pid from a stale pidfile.
func ownsCCX(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // pid from our own pidfile
	if err != nil {
		return false
	}
	// the buffer must hold more than MAX_PATH: an image path under a deep
	// tree would otherwise read as "not ours" (a Query error is a refusal)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	queryErr := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
	_ = windows.CloseHandle(h)
	if queryErr != nil {
		return false
	}
	path := windows.UTF16ToString(buf[:size])

	return strings.EqualFold(filepath.Base(path), filepath.Base(os.Args[0]))
}

// hardKill — TerminateProcess (exit code 1) for a daemon that overran its
// own drain budget: same finality as the unix SIGKILL. An open failure
// means the process is already gone — silent return.
func hardKill(pid int) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)) //nolint:gosec // our own overran daemon
	if err != nil {
		return // open error = already gone
	}
	_ = windows.TerminateProcess(h, 1) //nolint:gosec // our own overran daemon
	_ = windows.CloseHandle(h)
}

// escalateStop — after the graceful POST + portWait budget, a detached
// windows process receives no signals: hard kill by the (ownership-checked)
// pidfile pid, same killWait slot as the unix SIGKILL step.
func (d *HTTPDaemon) escalateStop(ctx context.Context, base string) error {
	if pid, ok := d.readPid(); ok && ownsCCX(pid) {
		hardKill(pid)
	}
	if d.waitPortClosed(ctx, base, killWait) {
		return nil
	}

	return fmt.Errorf("the daemon is still responding (logs: %s/daemon-*.log)", d.cfg.LogDir())
}
