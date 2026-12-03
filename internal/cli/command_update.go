package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/ivangurin/ccx/internal/updater"
)

// updateTimeout — the update flow's whole network budget: the updater
// rides http.DefaultClient (no deadline of its own), so a stalled CDN or
// proxy connection must end the command with an error, not hang.
//
//nolint:unused // windows-only registration: its only consumer, runUpdate, is build-tagged out on other OSes (same shape as runUpdate's own nolint)
const updateTimeout = 5 * time.Minute

// daemonNote — the replace tail's daemon report, returned through the
// error channel AFTER a successful image swap: the swap is done, so this
// never fails the update — updateFlow extracts it with errors.As and
// prints the matching closing lines. failed=false: no restart was needed
// (the daemon was not running, or the active provider is direct and needs
// no daemon); failed=true: a restart was owed and did not happen, provider
// is the recovery command's key (the literal <provider> placeholder when
// state.json is unreadable or names none — the hint must stay a runnable
// command shape, the same rule the swap-failure path follows). A
// successful restart is reported as a plain nil instead. Defined untagged
// so the portable updateFlow can read what the windows tail reports.
type daemonNote struct {
	failed   bool
	provider string
}

func (n daemonNote) Error() string {
	if !n.failed {
		return "no daemon restart was needed"
	}
	if n.provider != "" {
		return "the daemon did not restart — run: ccx use " + n.provider
	}

	return "the daemon did not restart"
}

// runUpdate — the ccx update body: the production wiring of updateFlow —
// the real GitHub endpoint, the baked Version as current, the per-OS
// replaceSelf tail. Registered windows-only (update_cmd_windows.go); on
// the other OSes the command does not exist and this body is unreachable —
// the flow it drives stays portable and is tested directly.
//
//nolint:unused // windows-only registration: newUpdateCmd (the only caller) is build-tagged out on other OSes
func runUpdate(_ []string, stdout io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()

	return updateFlow(ctx, updater.NewService(nil, ""), Version, replaceSelf, stdout)
}

// updateFlow — the update orchestration, the testable seam: fetch the
// latest release, gate on NeedsUpdate, pick the windows asset for the
// running arch, download it, fetch the release's sums — and only then
// verify, extract and replace. Verify runs on the downloaded ZIP bytes
// (the sums cover the zip asset itself), ExtractExe then pulls the zip's
// root ccx.exe — the bytes that reach the image slot (the amendment of
// 2026-12-03). Both sit BEFORE replace and before any local side effect:
// a mismatch or extraction failure aborts with exit 1 and the running
// binary untouched — the no-half-swap rule. The closing message follows
// the replace tail's daemon report (fix round 2): nil — the daemon was
// restarted after the swap (the windows tail brings it back for the
// state.json provider); a daemonNote — no restart happened or none was
// needed, with the recovery hint when one is owed; anything else is a
// real failure.
func updateFlow(ctx context.Context, s *updater.Service, current string, replace func([]byte) error, stdout io.Writer) int {
	// the line precedes the FIRST network call so a slow fetch has visible
	// feedback instead of hang-looking silence; the tag only the answer
	// carries, so the line names the request
	fmt.Fprint(stdout, "fetching latest release…\n")
	rel, err := s.FetchLatest(ctx)
	if err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	if !updater.NeedsUpdate(current, rel.TagName) {
		fmt.Fprintf(stdout, "ccx is up to date (%s)\n", rel.TagName)

		return 0
	}
	if current == "dev" {
		// a dev build never compares against v-tags — it always installs
		fmt.Fprintf(stdout, "current build is dev — installing %s\n", rel.TagName)
	}
	asset, ok := updater.PickAsset(rel, runtime.GOARCH)
	if !ok {
		fmt.Fprintf(stdout, "ccx: release %s carries no ccx-windows-%s asset\n", rel.TagName, runtime.GOARCH)

		return 1
	}
	data, err := s.Download(ctx, asset)
	if err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	sums, err := s.FetchSums(ctx, rel)
	if err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	if err := updater.Verify(sums, asset.Name, data); err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	exe, err := updater.ExtractExe(data)
	if err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	if err := replace(exe); err != nil {
		var note daemonNote
		if errors.As(err, &note) {
			// the swap succeeded — the note is only the daemon tail's
			// report; a failed restart owes the user the recovery hint,
			// not a failed update
			if note.failed {
				fmt.Fprintf(stdout, "ccx: %v\n", note)
				fmt.Fprintf(stdout, "updated to %s — restart the daemon to pick it up\n", rel.TagName)
			} else {
				fmt.Fprintf(stdout, "updated to %s\n", rel.TagName)
			}

			return 0
		}
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	fmt.Fprintf(stdout, "updated to %s — the daemon was restarted to pick it up\n", rel.TagName)

	return 0
}
