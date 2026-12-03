//go:build !windows

package flock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// lockFile — flock(2): exclusive, LOCK_NB when nb. Contention (EWOULDBLOCK)
// maps to ErrLocked; the kernel drops the lock when the fd closes.
func lockFile(f *os.File, nb bool) error {
	how := unix.LOCK_EX
	if nb {
		how |= unix.LOCK_NB
	}
	if err := unix.Flock(int(f.Fd()), how); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return ErrLocked
		}

		return fmt.Errorf("flock: flock: %w", err) //nolint:dupword // package prefix + the flock(2) syscall name — both belong
	}

	return nil
}
