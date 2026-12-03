package jsonfile

import (
	"os"
	"time"
)

// rename retry knobs are vars, not consts — a future windows-side test may
// shorten them.
var (
	renameAttempts   = 3
	renameRetryPause = 100 * time.Millisecond
)

// RenameWithRetry — os.Rename with the small sharing-violation retry, the
// one atomic-rename loop this package owns, exported for its non-JSON
// sibling (the updater's image swap — one implementation instead of
// duplicated knobs): on windows another process (AV, indexer — or a daemon
// still draining after its stop) can hold the target open for a moment,
// and MoveFileEx then answers a sharing violation. A unix rename error is
// real, but retrying it is harmless. Returns the bare os.Rename error —
// callers add their own operation context.
func RenameWithRetry(oldpath, newpath string) error {
	var err error
	for attempt := 1; ; attempt++ {
		err = os.Rename(oldpath, newpath)
		if err == nil {
			return nil
		}
		if attempt == renameAttempts {
			return err
		}
		time.Sleep(renameRetryPause)
	}
}
