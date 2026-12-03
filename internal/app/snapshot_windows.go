//go:build windows

package app

import (
	"os"
)

// snapshotKV — the forensics prefix on windows: no Getsid/Getrlimit there,
// so the snapshot logs what the OS answers (parent pid, own pid, debug);
// sid and rlimit_nofile are simply absent, not zero-faked.
func snapshotKV(debug bool) []any {
	return []any{
		"pid", os.Getpid(),
		"ppid", os.Getppid(),
		"debug", debug,
	}
}
