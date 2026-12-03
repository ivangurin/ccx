//go:build windows

package flock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// lockFile — LockFileEx on byte 0: exclusive, ALWAYS with
// LOCKFILE_FAIL_IMMEDIATELY — contention answers ERROR_LOCK_VIOLATION,
// mapped to ErrLocked whatever nb says. nb=false would mean a blocking
// lock, but a synchronous LockFileEx without FAIL_IMMEDIATELY is an
// uninterruptible kernel wait: on unix the blocking flock can still be
// interrupted (signals), windows has no interruptible equivalent in this
// seam — contention fails closed instead of hanging (the package's only
// waiting shape is LockWait polling TryLock; acquire keeps the nb param
// for the unix twin's signature). The kernel releases the lock when the
// handle closes — the auto-release-on-death invariant holds.
func lockFile(f *os.File, _ bool) error {
	how := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, ol); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return ErrLocked
		}

		return fmt.Errorf("flock: LockFileEx: %w", err)
	}

	return nil
}
