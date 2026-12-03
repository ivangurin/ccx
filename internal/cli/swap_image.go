package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// rename retry knobs mirror internal/pkg/jsonfile's (vars, not consts — a
// future windows-side test may shorten them).
var (
	renameAttempts   = 3
	renameRetryPause = 100 * time.Millisecond
)

// renameRetry — os.Rename with a small sharing-violation retry (the jsonfile
// pattern): on windows another process (AV, indexer — or a daemon still
// draining after its stop) can hold the target open for a moment, and
// MoveFileEx then answers a sharing violation. A unix rename error is real,
// but retrying it is harmless.
func renameRetry(oldpath, newpath string) error {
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

// swapImage — replace the file at target with data, mechanically: a temp
// file in the target's directory (a rename needs the same volume), the
// target renamed aside (a rename succeeds even against a live image), the
// temp renamed in, the aside rolled back if that fails. A .old left by a
// PREVIOUS update round is removed before the aside — the CURRENT .old
// cannot be cleaned after the swap (the updating process itself still
// runs the renamed image, and windows holds that name), so the next
// update's pre-aside remove is its cleaner. Any failure leaves the target
// either untouched or restored — never missing (no-half-swap). Portable
// on purpose: the mechanics are OS-neutral file ops, only the caller
// (replaceSelf) is windows-tagged.
func swapImage(target string, data []byte) error {
	old := target + ".old"
	// a previous round's leftover: absent is the norm, a locked one (its
	// process still alive) is the next update's problem — silent either
	// way; the aside below fails loudly if the name stays taken
	_ = os.Remove(old)

	// os.CreateTemp creates 0600 — windows ignores unix exec bits, but a
	// hypothetical future unix caller would land a non-executable binary
	// (windows-only today: the caller, replaceSelf, is windows-tagged).
	tmp, err := os.CreateTemp(filepath.Dir(target), "ccx-update-*")
	if err != nil {
		return fmt.Errorf("update: temp: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("update: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("update: close: %w", err)
	}
	if err := renameRetry(target, old); err != nil {
		return fmt.Errorf("update: aside: %w", err)
	}
	if err := renameRetry(tmpName, target); err != nil {
		_ = os.Rename(old, target) // rollback: the old binary back in place

		return fmt.Errorf("update: swap: %w", err)
	}
	// best-effort and expected to fail on windows: THIS process still
	// runs the renamed image, which holds the .old name — the NEXT
	// update's pre-aside remove is what actually cleans it
	_ = os.Remove(old)

	return nil
}
