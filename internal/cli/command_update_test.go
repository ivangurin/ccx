// command_update tests: the update orchestration (updateFlow) against an
// httptest fake shaped like release.yml's output — Task 7's fake shape,
// keyed to the RUNNING arch: updateFlow picks the asset by runtime.GOARCH
// (the flow is portable, so darwin tests exercise the real pick; only the
// command registration and the replace tail are windows-tagged). The
// served asset is a REAL zip (archive/zip writer) whose root ccx.exe entry
// carries the payload: the sums hash the ZIP bytes (the release contract),
// and replace must receive the EXTRACTED exe, not the zip — the amendment
// of 2026-12-03. The replace seam is a recorder — these tests pin the
// flow's decision order and its abort guarantees, not the filesystem swap.
package cli_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/ivangurin/ccx/internal/cli"
	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

// updateTag — the fake release's tag: newer than every current these
// tests pin, except the up-to-date case which uses it verbatim.
const updateTag = "v0.1.2"

// updateAssetName — the windows zip for the RUNNING arch: PickAsset keys
// on runtime.GOARCH, so the fake serves that arch's zip whatever host the
// suite runs on.
var updateAssetName = "ccx-windows-" + runtime.GOARCH + "-" + updateTag + ".zip"

// updateFake — knobs of the release fake: noWindows catalogues only the
// mac zip (the no-asset abort), noExe serves a zip whose ccx.exe sits
// under a directory instead of the root (the extraction abort),
// shaOverride replaces the windows zip's line in SHA256SUMS.txt (the
// mismatch abort).
type updateFake struct {
	noWindows   bool
	noExe       bool
	shaOverride string
}

// start serves the fake: the releases/latest catalog with BASE-swapped
// download URLs, the windows-<GOARCH> zip (a real zip built in-test), and
// SHA256SUMS.txt over both zips — the sums hash the ZIP bytes, the release
// contract. Returns the service aimed at the fake and the exe bytes the
// zip's payload entry carries (the bytes replace must receive).
func (f updateFake) start(t *testing.T) (*updater.Service, []byte) {
	t.Helper()

	// the release zip: root ccx.exe with the payload — or, for the noExe
	// knob, the exe nested under bin/ (the wrong shape a broken release
	// would ship)
	exeName := "ccx.exe"
	if f.noExe {
		exeName = "bin/ccx.exe"
	}
	exe := []byte("the extracted ccx.exe bytes — distinctive content")
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, err := zw.Create(exeName)
	require.NoError(t, err)
	_, err = w.Write(exe)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	asset := zipBuf.Bytes()

	assetSum := sha256.Sum256(asset)
	assetLine := hex.EncodeToString(assetSum[:]) + "  " + updateAssetName
	if f.shaOverride != "" {
		assetLine = f.shaOverride + "  " + updateAssetName
	}
	macSum := sha256.Sum256([]byte("the mac zip bytes"))
	macAsset := "ccx-mac-arm64-" + updateTag + ".zip"
	sums := hex.EncodeToString(macSum[:]) + "  " + macAsset + "\n" + assetLine + "\n"

	assets := `{"name":"` + macAsset + `","size":4200,` +
		`"browser_download_url":"BASE/` + macAsset + `"},` +
		`{"name":"SHA256SUMS.txt","size":200,"browser_download_url":"BASE/SHA256SUMS.txt"}`
	if !f.noWindows {
		assets = `{"name":"` + updateAssetName + `","size":4400,` +
			`"browser_download_url":"BASE/` + updateAssetName + `"},` + assets
	}
	body := `{"tag_name":"` + updateTag + `","name":"ccx ` + updateTag + `","prerelease":false,"assets":[` + assets + `]}`

	var ts *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/ivangurin/ccx/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.ReplaceAll(body, "BASE", ts.URL)))
	})
	mux.HandleFunc("/"+updateAssetName, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(asset)
	})
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sums))
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	return updater.NewService(nil, ts.URL), exe
}

// replaceRecorder — the replace seam under test: counts calls, captures
// the bytes, always succeeds (the filesystem swap itself is windows-only
// and not under test here).
type replaceRecorder struct {
	calls int
	data  []byte
}

func (r *replaceRecorder) replace(data []byte) error {
	r.calls++
	r.data = data

	return nil
}

// The whole happy path: a newer tag, sums matching the served zip —
// replace runs EXACTLY once with the EXTRACTED exe bytes (not the zip),
// exit 0, and the output names the new tag and the restart hint (a
// running daemon keeps serving the OLD image until restarted).
func TestUpdateFlow_Success(t *testing.T) {
	s, exe := updateFake{}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 0, code)
	require.Equal(t, 1, rec.calls)
	require.Equal(t, exe, rec.data)
	require.Contains(t, out.String(), updateTag)
	require.Contains(t, out.String(), "updated to "+updateTag)
	require.Contains(t, out.String(), "restart the daemon")
}

// Review Focus #1: a sha mismatch aborts BEFORE replace — the downloaded
// bytes never reach the local disk, exit 1, nothing handed to the seam.
func TestUpdateFlow_ShaMismatchNeverReplaces(t *testing.T) {
	s, _ := updateFake{shaOverride: strings.Repeat("0", 64)}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 1, code)
	require.Zero(t, rec.calls)
	require.Nil(t, rec.data)
	require.Contains(t, out.String(), "mismatch")
}

// Latest equals current: nothing to do — replace untouched, exit 0, the
// up-to-date message names the tag.
func TestUpdateFlow_UpToDate(t *testing.T) {
	s, _ := updateFake{}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, updateTag, rec.replace, &out)

	require.Equal(t, 0, code)
	require.Zero(t, rec.calls)
	require.Nil(t, rec.data)
	require.Contains(t, out.String(), "ccx is up to date ("+updateTag+")")
}

// Review Focus #2: a "dev" current (the local build — the baked Version)
// PROCEEDS, it never compares against v-tags: replace runs, exit 0, the
// output says what is being installed.
func TestUpdateFlow_DevCurrentProceeds(t *testing.T) {
	s, exe := updateFake{}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "dev", rec.replace, &out)

	require.Equal(t, 0, code)
	require.Equal(t, 1, rec.calls)
	require.Equal(t, exe, rec.data)
	require.Contains(t, out.String(), "current build is dev — installing "+updateTag)
}

// A release without a windows zip for the running arch aborts before any
// download: exit 1, nothing replaced, the message names the missing arch.
func TestUpdateFlow_NoAssetForArch(t *testing.T) {
	s, _ := updateFake{noWindows: true}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 1, code)
	require.Zero(t, rec.calls)
	require.Nil(t, rec.data)
	require.Contains(t, out.String(), runtime.GOARCH)
}

// A zip whose ccx.exe is not at the ROOT (a broken release) fails
// extraction after a clean verify: exit 1, nothing replaced — the zip's
// bytes must never reach the image slot.
func TestUpdateFlow_ZipWithoutRootExe(t *testing.T) {
	s, _ := updateFake{noExe: true}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 1, code)
	require.Zero(t, rec.calls)
	require.Nil(t, rec.data)
	require.Contains(t, out.String(), "ccx.exe")
}

// The non-windows replaceSelf stub answers "windows-only" and never
// pretends to swap. The real self-replace is windows-tagged (it stops the
// daemon and replaces the running image) — untestable here, skipped there.
func TestReplaceSelf_NonWindowsStubRefuses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the real self-replace is windows-only")
	}

	err := cli.ReplaceSelfForTest([]byte("nothing"))

	require.ErrorContains(t, err, "windows-only")
}
