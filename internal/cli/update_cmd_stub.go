//go:build !windows

package cli

import (
	"io"

	"github.com/spf13/cobra"
)

// newUpdateCmd — nil on non-windows: the update command stays
// unregistered, so `ccx update` rides root's provider shortcut and fails
// like any unknown provider key (the owner-approved shape).
func newUpdateCmd(_ io.Writer) *cobra.Command {
	return nil
}
