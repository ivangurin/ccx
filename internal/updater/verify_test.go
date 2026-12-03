// Verify tests: the sha gate. A flipped byte must name BOTH sums (which
// side is wrong is the first question a person asks), and an asset the
// sums don't list is an error, never a skip — unverified bytes never
// install.
package updater_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

const verifyAsset = "ccx-windows-amd64-v0.1.2.zip"

// sha256Hex — the digest line sha256sum would write for data.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

func TestVerify_GoodData(t *testing.T) {
	data := []byte("the asset bytes, exactly as downloaded")
	sums := map[string]string{verifyAsset: sha256Hex(data)}

	require.NoError(t, updater.Verify(sums, verifyAsset, data))
}

func TestVerify_MismatchNamesBothSums(t *testing.T) {
	good := []byte("the asset bytes, exactly as downloaded")
	bad := append([]byte(nil), good...)
	bad[0] ^= 1
	sums := map[string]string{verifyAsset: sha256Hex(good)}

	err := updater.Verify(sums, verifyAsset, bad)

	require.Error(t, err)
	require.ErrorContains(t, err, sha256Hex(good))
	require.ErrorContains(t, err, sha256Hex(bad))
}

func TestVerify_AssetNotListed(t *testing.T) {
	err := updater.Verify(map[string]string{"ccx-mac-arm64-v0.1.2.zip": "00"}, verifyAsset, []byte("x"))

	require.ErrorContains(t, err, verifyAsset)
}
