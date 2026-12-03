//go:build windows

package cli

import (
	"io"

	"github.com/spf13/cobra"
)

// newUpdateCmd — the windows-only registration: the self-replace tail is
// windows-shaped (rename-aside against a live image), so the command
// exists only there.
func newUpdateCmd(stdout io.Writer) *cobra.Command {
	return bodyCmd(stdout, "update", "update ccx from GitHub releases (windows)", runUpdate)
}
