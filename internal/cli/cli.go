// Package cli — cobra command tree for ccx. Every command is a thin cobra
// shell over a runXxx(args, stdout) int body (argv-style args, args[0] is the
// command name): the bodies keep the bash-ccx exit codes and hint texts that
// the ported tests pin, cobra owns parsing, help and shell completion.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ivangurin/ccx/internal/pkg/console"
	"github.com/spf13/cobra"
)

// Version is set at build time (-X ...cli.Version=...), dev — locally.
var Version = "dev"

// exitError carries a command body's non-zero exit code through cobra's
// error channel; the body already printed its own message, so Execute must
// not print anything for it.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// shortAliases — bash-ccx single-dash command aliases (ccx -l == ccx list).
// cobra has no such notion for subcommands, so the first argument is rewritten
// before parsing.
var shortAliases = map[string]string{"-l": "list", "-s": "status", "-e": "edit"}

// Execute runs the command; returns the process exit code.
//
// Console prep is GLOBAL with an undo (final-review ruling, 2026-12-04):
// non-ASCII glyphs (—, ·, →, ★, ⚠) sit in everyday output — list/status/
// help/update — and both conhost and Windows Terminal decode console output
// with the console's OEM codepage by default, so scoping the prep to the
// menu/tester render paths left day-one output mojibake everywhere else.
// Prepare runs once here for every command; the deferred Restore puts the
// codepages back on every exit path (windows-only pair, no-ops elsewhere —
// Prepare also bails early on a non-console stdout, so the daemon child,
// whose stdout is its log file, is untouched).
func Execute(args []string, stdout io.Writer) int {
	console.Prepare()
	defer console.Restore()

	return executeCobra(args, stdout)
}

// executeCobra — Execute's body after the console prep: the alias rewrite,
// the root build, the run and the exit-code mapping (extracted so the
// Prepare/Restore pair wraps every path, printing included).
func executeCobra(args []string, stdout io.Writer) int {
	if len(args) > 0 {
		if full, ok := shortAliases[args[0]]; ok {
			args = append([]string{full}, args[1:]...)
		}
	}

	root := newRootCmd(stdout)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return 0
	}
	if ee, ok := errors.AsType[exitError](err); ok {
		return ee.code
	}
	// cobra-level failure (unknown flag, bad flag value): ccx prints errors
	// to stdout with the "ccx: " prefix like every command body does
	fmt.Fprintf(stdout, "ccx: %v\n", err)

	return 1
}

// runFunc is a command body: argv-style args (args[0] is the command name).
type runFunc func(args []string, stdout io.Writer) int

// pathOverrides — the two data-file path overrides as real cobra persistent
// flags on root (visible in every command's help and in shell completion).
// Cobra owns the parsing; PersistentPreRun applies a set flag to the process
// env — flag > env precedence, Setenv overwrites — so every command keeps
// reading the one config.NewFromEnv and a daemon spawned later inherits the
// override through its os.Environ(). No flag for state.json: CCX_HOME moves
// the whole data root instead.
type pathOverrides struct {
	providers string
	settings  string
}

func (o *pathOverrides) bind(cmd *cobra.Command) {
	fl := cmd.PersistentFlags()
	fl.StringVar(&o.providers, "providers-file", "",
		"providers.json path override (default: CCX_PROVIDERS > ~/.ccx/providers.json)")
	fl.StringVar(&o.settings, "settings-file", "",
		"settings.json path override (default: CCX_SETTINGS > ~/.claude/settings.json)")
}

func (o *pathOverrides) apply() {
	if o.providers != "" {
		// Setenv cannot fail for a compile-time constant key (it only
		// rejects empty keys and keys containing '=' or NUL)
		_ = os.Setenv("CCX_PROVIDERS", o.providers)
	}
	if o.settings != "" {
		_ = os.Setenv("CCX_SETTINGS", o.settings) //nolint:errcheck // constant key, cannot fail
	}
}

// bodyCmd wraps a command body into a cobra command. Positional-argument
// counting stays in the body (its messages are part of the pinned behavior),
// so cobra accepts any arguments.
func bodyCmd(stdout io.Writer, use, short string, run runFunc) *cobra.Command {
	name := use
	for i, r := range use {
		if r == ' ' {
			name = use[:i]

			break
		}
	}

	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			return toErr(run(append([]string{name}, args...), stdout))
		},
	}
}

func toErr(code int) error {
	if code == 0 {
		return nil
	}

	return exitError{code: code}
}

func newRootCmd(stdout io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:   "ccx [provider [model]]",
		Short: "ccx — switching LLM providers for Claude Code",
		Long: "ccx — switching LLM providers for Claude Code.\n\n" +
			"Without arguments: interactive menu (provider → model).\n" +
			"`ccx <provider> [model]` is a shortcut for `ccx use <provider> [model]`.",
		Version: Version,
		// an unknown first argument is not an error: it is a provider key
		// (`ccx zai`, `ccx zai glm-5.3` — bash parity)
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				return toErr(runMenu(nil, stdout))
			}

			return toErr(runUse(append([]string{"use"}, args...), stdout))
		},
	}
	root.SetOut(stdout)
	root.SetErr(stdout)
	root.SetVersionTemplate("ccx {{.Version}}\n")

	var paths pathOverrides
	paths.bind(root)
	root.PersistentPreRun = func(_ *cobra.Command, _ []string) {
		paths.apply()
	}

	use := bodyCmd(stdout, "use <provider> [model]", "switch to a provider (and model)", runUse)
	list := bodyCmd(stdout, "list", "providers and models", runList)
	status := bodyCmd(stdout, "status", "active provider/model, daemon state", runStatus)
	edit := bodyCmd(stdout, "edit", "open providers.json in $EDITOR", runEdit)
	stop := bodyCmd(stdout, "stop", "stop the daemon", runStop)
	restore := bodyCmd(stdout, "restore", "restore the original settings.json from the one-time backup", runRestore)
	auth := bodyCmd(stdout, "auth [provider]", "login flow (copilot/codex); no argument — auth state", runAuth)
	version := bodyCmd(stdout, "version", "binary version", func(_ []string, out io.Writer) int {
		fmt.Fprintf(out, "ccx %s\n", Version)

		return 0
	})

	root.AddCommand(use, list, status, newTestCmd(stdout), newInitCmd(stdout), edit,
		newServeCmd(), stop, restore, auth, version)
	// windows-only command (the self-replace tail); nil on the other OSes —
	// there `ccx update` rides the provider shortcut instead
	if u := newUpdateCmd(stdout); u != nil {
		root.AddCommand(u)
	}

	return root
}
