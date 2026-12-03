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
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
// the bytes, answers the injected error (nil by default — the filesystem
// swap and the daemon restart themselves are windows-only and not under
// test here).
type replaceRecorder struct {
	calls int
	data  []byte
	err   error
}

func (r *replaceRecorder) replace(data []byte) error {
	r.calls++
	r.data = data

	return r.err
}

// The whole happy path: a newer tag, sums matching the served zip —
// replace runs EXACTLY once with the EXTRACTED exe bytes (not the zip),
// exit 0, and the output names the new tag and the daemon restart (the
// windows tail brings the daemon back after the swap — a nil from the
// seam is its success report).
func TestUpdateFlow_Success(t *testing.T) {
	s, exe := updateFake{}.start(t)
	var rec replaceRecorder
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 0, code)
	require.Equal(t, 1, rec.calls)
	require.Equal(t, exe, rec.data)
	require.Contains(t, out.String(), updateTag)
	require.Contains(t, out.String(), "fetching latest release…")
	require.Contains(t, out.String(), "updated to "+updateTag)
	require.Contains(t, out.String(), "the daemon was restarted")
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

// Fix round 2, finding 2 — the restart-failed note: the swap succeeded,
// the daemon did not come back. The update still succeeds (exit 0), the
// output carries the warning with the recovery command and the manual
// restart hint (the hint lives ONLY on this path).
func TestUpdateFlow_RestartFailedNote(t *testing.T) {
	s, _ := updateFake{}.start(t)
	rec := replaceRecorder{err: cli.DaemonNoteForTest(true, "zai")}
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 0, code)
	require.Equal(t, 1, rec.calls)
	require.Contains(t, out.String(), "ccx: the daemon did not restart — run: ccx use zai")
	require.Contains(t, out.String(), "updated to "+updateTag+" — restart the daemon to pick it up")
}

// The no-daemon note: nothing was stopped, nothing restarted — plain
// success, no restart claim, no hint.
func TestUpdateFlow_NoDaemonNote(t *testing.T) {
	s, _ := updateFake{}.start(t)
	rec := replaceRecorder{err: cli.DaemonNoteForTest(false, "")}
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 0, code)
	require.Equal(t, 1, rec.calls)
	require.Contains(t, out.String(), "updated to "+updateTag+"\n")
	require.NotContains(t, out.String(), "restart")
}

// A plain error from the replace seam is still a failed update: exit 1 —
// the daemonNote extraction must never swallow a real error.
func TestUpdateFlow_ReplaceFailureFails(t *testing.T) {
	s, _ := updateFake{}.start(t)
	rec := replaceRecorder{err: errors.New("swap exploded")}
	var out bytes.Buffer

	code := cli.UpdateFlowForTest(context.Background(), s, "0.0.1", rec.replace, &out)

	require.Equal(t, 1, code)
	require.Equal(t, 1, rec.calls)
	require.Contains(t, out.String(), "ccx: swap exploded")
	require.NotContains(t, out.String(), "updated to")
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

// swapImage tests — the portable image mechanics (finding 3 of fix round
// 2): a real target file in a temp dir, no daemon, no os.Executable. What
// stays darwin-untestable: the true rollback line (aside succeeded, swap
// rename failed — no injection point on darwin once the target is renamed
// away; it rides RenameWithRetry like the dance's other renames now, and
// a rollback that fails even retried names the .old spot in its error)
// and the windows fact that the post-swap .old remove fails because
// THIS process holds the renamed image.

// The happy swap: the target's bytes become data, nothing lingers — the
// temp is cleaned by the defer, the aside by the post-swap remove.
func TestSwapImage_ReplacesTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ccx.exe")
	require.NoError(t, os.WriteFile(target, []byte("the old image"), 0o600))

	require.NoError(t, cli.SwapImageForTest(target, []byte("the new image")))

	got, err := os.ReadFile(target) //nolint:gosec // test-built temp path
	require.NoError(t, err)
	require.Equal(t, []byte("the new image"), got)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no .old, no temp leftover")
	require.Equal(t, "ccx.exe", entries[0].Name())
}

// A stale .old from a PREVIOUS update round is removed before the aside
// (fix round 2, finding 1): the end state after a successful swap is one
// file — on darwin both removes land; on windows the CURRENT .old
// outlives the process (the running image holds it) and the next update's
// pre-aside remove is its cleaner.
func TestSwapImage_CleansStaleOld(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ccx.exe")
	require.NoError(t, os.WriteFile(target, []byte("the old image"), 0o600))
	require.NoError(t, os.WriteFile(target+".old", []byte("a previous round's leftover"), 0o600))

	require.NoError(t, cli.SwapImageForTest(target, []byte("the new image")))

	got, err := os.ReadFile(target) //nolint:gosec // test-built temp path
	require.NoError(t, err)
	require.Equal(t, []byte("the new image"), got)
	require.NoFileExists(t, target+".old")
}

// A .old the pre-aside remove cannot clear (here: a non-empty directory
// squatting on the name) fails the aside BEFORE the target moves: error
// returned, target bytes unchanged, no temp leftover — the no-half-swap
// rule. (An EMPTY directory would be removed by os.Remove and the swap
// would proceed — hence the held file inside.)
func TestSwapImage_AsideFailureKeepsTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ccx.exe")
	require.NoError(t, os.WriteFile(target, []byte("the old image"), 0o600))
	squat := target + ".old"
	require.NoError(t, os.Mkdir(squat, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(squat, "held"), []byte("x"), 0o600))

	err := cli.SwapImageForTest(target, []byte("the new image"))

	require.ErrorContains(t, err, "aside")
	got, readErr := os.ReadFile(target) //nolint:gosec // test-built temp path
	require.NoError(t, readErr)
	require.Equal(t, []byte("the old image"), got)
	entries, listErr := os.ReadDir(dir)
	require.NoError(t, listErr)
	require.Len(t, entries, 2, "the untouched target + the squatting dir — no temp file left behind")
}
