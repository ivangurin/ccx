package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"

	"github.com/ivangurin/ccx/internal/updater"
)

// runUpdate — the ccx update body: the production wiring of updateFlow —
// the real GitHub endpoint, the baked Version as current, the per-OS
// replaceSelf tail. Registered windows-only (update_cmd_windows.go); on
// the other OSes the command does not exist and this body is unreachable —
// the flow it drives stays portable and is tested directly.
//
//nolint:unused // windows-only registration: newUpdateCmd (the only caller) is build-tagged out on other OSes
func runUpdate(_ []string, stdout io.Writer) int {
	return updateFlow(context.Background(), updater.NewService(nil, ""), Version, replaceSelf, stdout)
}

// updateFlow — the update orchestration, the testable seam: fetch the
// latest release, gate on NeedsUpdate, pick the windows asset for the
// running arch, download it, fetch the release's sums — and only then
// verify, extract and replace. Verify runs on the downloaded ZIP bytes
// (the sums cover the zip asset itself), ExtractExe then pulls the zip's
// root ccx.exe — the bytes that reach the image slot (the amendment of
// 2026-12-03). Both sit BEFORE replace and before any local side effect:
// a mismatch or extraction failure aborts with exit 1 and the running
// binary untouched — the no-half-swap rule.
func updateFlow(ctx context.Context, s *updater.Service, current string, replace func([]byte) error, stdout io.Writer) int {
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
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}
	fmt.Fprintf(stdout, "updated to %s — restart the daemon to pick it up\n", rel.TagName)

	return 0
}
