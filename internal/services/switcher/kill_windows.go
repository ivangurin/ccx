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

// pidAlive — OpenProcess + zero-timeout wait probe: ERROR_ACCESS_DENIED
// means the pid exists but is foreign/protected (the EPERM branch's twin),
// a gone pid answers ERROR_INVALID_PARAMETER. OpenProcess alone also
// succeeds for a process that has TERMINATED while someone still holds a
// handle to it (the unix zombie twin), so aliveness is decided by a wait on
// the SYNCHRONIZE-opened handle: WAIT_OBJECT_0 = terminated, WAIT_TIMEOUT =
// still running, any other result keeps the conservative alive answer.
func pidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // pid from our own pidfile
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	ev, _ := windows.WaitForSingleObject(h, 0)
	_ = windows.CloseHandle(h)
	if ev == windows.WAIT_OBJECT_0 {
		return false // the handle is signaled: the process has terminated
	}

	// WAIT_TIMEOUT = still running. Any other wait result (a wait failure)
	// also lands here on purpose: a false "dead" would break the drain wait,
	// a false "alive" only costs poll time.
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
	name := filepath.Base(path)
	// after a ccx update the OLD image lives on as ccx.exe.old (the
	// rename-aside), and a hung daemon may still run from it (replaceSelf
	// stops the daemon only when /health answers) — strip a trailing .old
	// so such a process stays killable by the next stop/drain ladder. The
	// pidfile remains the primary gate; this only widens the name check to
	// the previous update's image.
	if n := len(name) - len(".old"); n > 0 && strings.EqualFold(name[n:], ".old") {
		name = name[:n]
	}
	// os.Executable, NOT os.Args[0]: the invoked command may be a bare
	// "ccx" (cmd.exe resolves the .exe itself) while the image name is
	// always the real "ccx.exe" — an Args[0]-based comparison would read
	// every such daemon as foreign and make Stop refuse. os.Executable is
	// the running process's real image path, so the basenames match
	// however the caller was invoked.
	self, exeErr := os.Executable()
	if exeErr != nil {
		return false // cannot establish our own name — the gate fails closed
	}

	return strings.EqualFold(name, filepath.Base(self))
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
