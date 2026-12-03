//go:build !windows

package app

import (
	"os"

	"golang.org/x/sys/unix"
)

// snapshotKV — the forensics prefix: parent, session, fd ceiling. x/sys/unix
// so GOOS=linux compiles too (stdlib syscall.Getsid is darwin-only).
func snapshotKV(debug bool) []any {
	var nofile uint64
	var rl unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &rl); err == nil {
		nofile = rl.Cur
	}
	sid, sidErr := unix.Getsid(os.Getpid())
	if sidErr != nil {
		sid = -1
	}

	return []any{
		"pid", os.Getpid(),
		"ppid", os.Getppid(),
		"sid", sid,
		"rlimit_nofile", nofile,
		"debug", debug,
	}
}
