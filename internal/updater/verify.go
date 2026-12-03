package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Verify — the downloaded bytes against the release's sums: sha256(data)
// hex must equal sums[assetName]. An asset the sums don't list is an
// error, never a skip, and a mismatch names BOTH sums (which side is
// wrong is the first question). This is the update flow's gate: the
// caller runs it BEFORE any local side effect, so a failed verify leaves
// the old binary untouched.
func Verify(sums map[string]string, assetName string, data []byte) error {
	want, ok := sums[assetName]
	if !ok {
		return fmt.Errorf("updater: %s is not listed in SHA256SUMS.txt", assetName)
	}

	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != want {
		return fmt.Errorf("updater: sha256 mismatch for %s: SHA256SUMS.txt says %s, download hashes %s", assetName, want, got)
	}

	return nil
}
