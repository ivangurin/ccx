//go:build windows

package flock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// lockFile — LockFileEx on byte 0: exclusive, failing immediately on
// contention (TryLock semantics; LockWait polls TryLock, there is no
// blocking call in this package). The kernel releases the lock when the
// handle closes — the auto-release-on-death invariant holds.
func lockFile(f *os.File, nb bool) error {
	how := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if nb {
		how |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, ol); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return ErrLocked
		}

		return fmt.Errorf("flock: LockFileEx: %w", err)
	}

	return nil
}
