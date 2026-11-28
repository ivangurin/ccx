package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ivangurin/ccx/internal/cli"
	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	suite_provider "github.com/ivangurin/ccx/internal/pkg/suite/provider"
	"github.com/stretchr/testify/require"
)

// The flag literals are the user-facing API this file pins — named once.
const (
	flagProviders = "--providers-file"
	flagSettings  = "--settings-file"
)

// saveCustomProviders writes a providers file at an arbitrary path (outside
// the sandbox's ProvidersPath) with a single recognizable provider.
func saveCustomProviders(t *testing.T, path, key string) {
	t.Helper()
	p := &models.Providers{}
	p.Providers.Set(key, &models.Profile{
		Name:     key + "-name",
		Protocol: models.ProtocolAnthropic,
		BaseURL:  "https://" + key + ".example.com",
		Models:   []models.Model{{ID: "m-" + key, Default: true}},
	})
	require.NoError(t, config.SaveProviders(path, p))
}

// --providers-file reroutes providers.json for the whole command: `ccx list`
// reads the flagged file, not the sandbox's CCX_HOME one. The flag applies
// at Execute level (before cobra), so it rides on any command.
func TestExecute_ProvidersFileFlag(t *testing.T) {
	sp := suite_provider.NewProvider(t) // CCX_PROVIDERS stays unset → sandbox default
	t.Setenv("CCX_PROVIDERS", "")       // restore the process env after Execute's Setenv
	custom := filepath.Join(t.TempDir(), "custom-providers.json")
	saveCustomProviders(t, custom, profZai)
	var out bytes.Buffer

	code := cli.Execute([]string{cmdList, flagProviders, custom}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), profZai)
	// the sandbox providers.json does not exist: without the flag `list`
	// would print the init hint — the flag is what routed the read
	require.NotContains(t, out.String(), "ccx init")
	require.NoFileExists(t, sp.Config.ProvidersPath())
}

// The --flag=value form parses the same way as the two-token form.
func TestExecute_ProvidersFileFlag_EqualsForm(t *testing.T) {
	suite_provider.NewProvider(t)
	t.Setenv("CCX_PROVIDERS", "")
	custom := filepath.Join(t.TempDir(), "custom-providers.json")
	saveCustomProviders(t, custom, profZai)
	var out bytes.Buffer

	code := cli.Execute([]string{cmdList, flagProviders + "=" + custom}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), profZai)
	require.NotContains(t, out.String(), "ccx init")
}

// --settings-file reroutes settings.json the same way: `ccx restore` copies
// the backup back over the FLAGGED settings file, not CCX_SETTINGS's.
// The custom dir is a SUBDIR of t.TempDir(): the suite provider takes the
// TempDir itself as its sandbox root — a second t.TempDir() call returns the
// same directory and the paths would collide.
func TestExecute_SettingsFileFlag(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	t.Setenv("CCX_SETTINGS", "")                                                                           // restore the process env after Execute's Setenv
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{"env": {"SANDBOX": "1"}}`), 0o600)) //nolint:gosec // test sandbox
	dir := filepath.Join(t.TempDir(), "custom")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	settings := filepath.Join(dir, "settings.json")
	backup := settings + ".bak"
	require.NoError(t, os.WriteFile(settings, []byte(`{"env": {"ANTHROPIC_BASE_URL": "https://daemon"}}`), 0o600)) //nolint:gosec // test sandbox
	require.NoError(t, os.WriteFile(backup, []byte(`{"env": {}}`), 0o600))                                         //nolint:gosec // test sandbox
	var out bytes.Buffer

	code := cli.Execute([]string{"restore", flagSettings, settings}, &out)

	require.Equal(t, 0, code)
	require.JSONEq(t, `{"env": {}}`, readFile(t, settings))
	// the one-time backup survives the restore
	require.JSONEq(t, `{"env": {}}`, readFile(t, backup))
	// the sandbox settings.json is untouched: the flag routed the write
	require.JSONEq(t, `{"env": {"SANDBOX": "1"}}`, readFile(t, sp.Config.SettingsPath()))
}

// Precedence: a flag beats an env var (CLI args are the most specific).
// The env var alone would point `list` at the sandbox file — the flag wins.
func TestExecute_PathFlagsBeatEnv(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), &models.Providers{}))
	t.Setenv("CCX_PROVIDERS", sp.Config.ProvidersPath())
	custom := filepath.Join(t.TempDir(), "custom", "providers.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(custom), 0o750))
	saveCustomProviders(t, custom, profZai)
	var out bytes.Buffer

	code := cli.Execute([]string{cmdList, flagProviders, custom}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), profZai)
	require.NotContains(t, out.String(), "No providers")
}

// The flags are stripped before cobra dispatch: the root provider shortcut
// keeps its positional parsing and a full switch lands in the flagged files
// (direct anthropic writes the upstream straight into settings.json).
func TestExecute_ShortcutWithPathFlags(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	t.Setenv("CCX_PROVIDERS", "")
	t.Setenv("CCX_SETTINGS", "")
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{"env": {}}`), 0o600)) //nolint:gosec // test sandbox
	p := &models.Providers{Daemon: &models.Daemon{Port: freePort(t)}}
	p.Providers.Set(profZai, &models.Profile{
		Name:     profZaiName,
		Protocol: models.ProtocolAnthropic,
		BaseURL:  "https://api.z.ai/api/anthropic",
		Models: []models.Model{
			{ID: "glm-5.3[1m]", Default: true},
			{ID: modelGLMFlash},
		},
	})
	customProviders := filepath.Join(t.TempDir(), "custom", "providers.json")
	customSettings := filepath.Join(t.TempDir(), "custom", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(customProviders), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Dir(customSettings), 0o750))
	require.NoError(t, config.SaveProviders(customProviders, p))
	require.NoError(t, os.WriteFile(customSettings, []byte(`{"env": {}}`), 0o600)) //nolint:gosec // test sandbox
	var out bytes.Buffer

	code := cli.Execute([]string{profZai, modelGLMFlash, flagProviders, customProviders, flagSettings, customSettings}, &out)

	require.Equal(t, 0, code, "output: %s", out.String())
	require.Contains(t, out.String(), modelGLMFlash)
	// the switch landed in the flagged files
	require.Contains(t, readFile(t, customSettings), "api.z.ai")
	st := readStateFile(t, sp.Config.StatePath()) // state stays in the sandbox home (no flag for it)
	require.Equal(t, profZai, st.Provider)
	// the sandbox settings.json is untouched
	require.JSONEq(t, `{"env": {}}`, readFile(t, sp.Config.SettingsPath()))
}

// A dangling --providers-file with no value is a usage error: the flags are
// real cobra persistent flags (parsing is cobra's own), a missing value is
// cobra's "flag needs an argument".
func TestExecute_DanglingPathFlagStaysInArgv(t *testing.T) {
	suite_provider.NewProvider(t)
	t.Setenv("CCX_PROVIDERS", "")
	var out bytes.Buffer

	code := cli.Execute([]string{cmdList, flagProviders}, &out)

	require.NotEqual(t, 0, code)
	require.Contains(t, out.String(), "flag needs an argument")
}

// The path flags are discoverable: real cobra persistent flags show up in
// the root help (and as Global Flags on every subcommand).
func TestExecute_HelpShowsPathFlags(t *testing.T) {
	var out bytes.Buffer

	code := cli.Execute([]string{"--help"}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), flagProviders)
	require.Contains(t, out.String(), flagSettings)
}

// The test command's --provider accepts the equals form once its parsing is
// cobra's (the manual argv loop only matched the two-token form). A
// nonexistent key fails structurally — no network involved.
func TestExecute_TestProviderFlag_EqualsForm(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), &models.Providers{}))
	var out bytes.Buffer

	code := cli.Execute([]string{cmdTest, flagProvider + "=nope"}, &out)

	require.Equal(t, 1, code)
	require.Contains(t, out.String(), "unknown provider: nope")
}
