package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

// swapImage — replace the file at target with data, mechanically: a temp
// file in the target's directory (a rename needs the same volume), the
// target renamed aside (a rename succeeds even against a live image), the
// temp renamed in, the aside rolled back if that fails. A .old left by a
// PREVIOUS update round is removed before the aside — the CURRENT .old
// cannot be cleaned after the swap (the updating process itself still
// runs the renamed image, and windows holds that name), so the next
// update's pre-aside remove is its cleaner. Any failure leaves the target
// either untouched or restored — never missing while the rollback can
// still land (no-half-swap; a rollback that fails even retried names the
// .old spot in its error instead). All renames — aside, swap-in,
// rollback — ride jsonfile.RenameWithRetry, the ONE atomic-rename
// implementation (its sharing-violation retry covers an AV/indexer or a
// still-draining daemon holding a name). Portable on purpose: the
// mechanics are OS-neutral file ops, only the caller (replaceSelf) is
// windows-tagged.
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
	if err := jsonfile.RenameWithRetry(target, old); err != nil {
		return fmt.Errorf("update: aside: %w", err)
	}
	if err := jsonfile.RenameWithRetry(tmpName, target); err != nil {
		// The rollback rides the retry because it is the dance's MOST
		// AV-exposed rename: the .old image is the previous update's
		// freshly-written file (unknown hash, a scanner-tracked subject)
		// AND it was just renamed aside — a move is exactly what re-opens
		// a name for scanning. A spurious sharing violation is most likely
		// HERE, and a failure here does not just fail the update, it
		// leaves the target MISSING. The retry absorbs the short hold; if
		// even it fails, the error must say where the old binary sits.
		if rbErr := jsonfile.RenameWithRetry(old, target); rbErr != nil {
			return fmt.Errorf("update: swap failed and rollback failed — %s may be MISSING; the old binary is at %s.old: %w",
				target, target, errors.Join(err, rbErr))
		}

		return fmt.Errorf("update: swap: %w", err)
	}
	// best-effort and expected to fail on windows: THIS process still
	// runs the renamed image, which holds the .old name — the NEXT
	// update's pre-aside remove is what actually cleans it
	_ = os.Remove(old)

	return nil
}
