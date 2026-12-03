// PickAsset tests: the windows zip for the running arch. The mac zip,
// the wrong-arch windows zip, and the sums file in the same list must
// not match — the prefix carries the arch AND the trailing dash.
package updater_test

import (
	"testing"

	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

func pickRelease() updater.Release {
	return updater.Release{
		TagName: "v0.1.2",
		Assets: []updater.Asset{
			{Name: "ccx-mac-arm64-v0.1.2.zip", BrowserDownloadURL: "https://example.test/ccx-mac-arm64-v0.1.2.zip"},
			{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://example.test/SHA256SUMS.txt"},
			{Name: "ccx-windows-arm64-v0.1.2.zip", BrowserDownloadURL: "https://example.test/ccx-windows-arm64-v0.1.2.zip"},
			{Name: "ccx-windows-amd64-v0.1.2.zip", BrowserDownloadURL: "https://example.test/ccx-windows-amd64-v0.1.2.zip"},
		},
	}
}

// The amd64 pick finds the amd64 zip with its download URL — the mac
// and arm64 entries in the same list don't match.
func TestPickAsset_FindsArchZip(t *testing.T) {
	a, ok := updater.PickAsset(pickRelease(), "amd64")

	require.True(t, ok)
	require.Equal(t, updater.Asset{
		Name:               "ccx-windows-amd64-v0.1.2.zip",
		BrowserDownloadURL: "https://example.test/ccx-windows-amd64-v0.1.2.zip",
	}, a)
}

// A wrong arch answers false: only the ccx-windows-<goarch>- prefix
// matches, so the arm64 zip and the 386 ask never pair up.
func TestPickAsset_WrongArch(t *testing.T) {
	_, ok := updater.PickAsset(pickRelease(), "386")

	require.False(t, ok)
}

// A mac-only release (the pre-windows pipeline) has nothing to pick.
func TestPickAsset_MacOnlyRelease(t *testing.T) {
	rel := updater.Release{
		TagName: "v0.4.0",
		Assets: []updater.Asset{
			{Name: "ccx-mac-arm64-v0.4.0.zip"},
			{Name: "ccx-mac-amd64-v0.4.0.zip"},
		},
	}

	_, ok := updater.PickAsset(rel, "amd64")

	require.False(t, ok)
}
