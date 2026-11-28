package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/ivangurin/ccx/internal/provider"
	"github.com/ivangurin/ccx/internal/services/tester"
	"github.com/spf13/cobra"
)

// runTest — the ccx test body: validate providers.json and probe every
// provider and model with a real request through a temporary daemon. The
// live view repaints in place on a terminal (providers → models, running →
// ✓/✗ with the cause on the line) and degrades to plain appended lines on a
// pipe; exit 1 on any failure. providerFilter is the optional --provider
// key (cobra-parsed; empty — probe every provider).
func runTest(providerFilter string, stdout io.Writer) int {
	opts := &tester.Options{Version: "test", Provider: providerFilter}
	p, err := provider.NewEnv()
	if err != nil {
		fmt.Fprintf(stdout, "ccx: %v\n", err)

		return 1
	}

	// TTY detection on the real stdout (not the injected writer): the
	// repaint escape codes would smear a redirected pipe; tests drive the
	// non-TTY path through cli.Execute and unit-test the TTY frame directly
	tty := false
	if f, ok := stdout.(*os.File); ok {
		info, statErr := f.Stat()
		if statErr == nil && info.Mode()&os.ModeCharDevice != 0 {
			tty = true
		}
	}
	render := tester.NewRenderer(stdout, tty)
	opts.OnUpdate = render.Update

	report := p.GetTesterService().Run(context.Background(), *opts)
	render.Finish(report)

	if report.ProvidersOK < report.TotalProviders || report.ModelsOK < report.TotalModels {
		return 1
	}

	return 0
}

// newTestCmd — ccx test [--provider <key> | -p <key>]: cobra owns the flag
// parsing like every other command (serve/init style). Positional arguments
// are still a usage error — the body keeps the bash-parity message the
// ported tests pin.
func newTestCmd(stdout io.Writer) *cobra.Command {
	var providerFilter string
	cmd := &cobra.Command{
		Use:   "test [--provider <key>]",
		Short: "probe providers and models (real requests, temp daemons)",
		Args:  cobra.ArbitraryArgs, // the positional check lives in RunE (pinned message)
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				fmt.Fprintf(stdout, "ccx: unknown argument %q — usage: ccx test [--provider <key>]\n", args[0])

				return toErr(1)
			}

			return toErr(runTest(providerFilter, stdout))
		},
	}
	cmd.Flags().StringVarP(&providerFilter, "provider", "p", "", "providers.json key to probe (default: every provider)")

	return cmd
}
