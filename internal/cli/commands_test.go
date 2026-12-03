package cli_test

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/ivangurin/ccx/internal/cli"
	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
	suite_provider "github.com/ivangurin/ccx/internal/pkg/suite/provider"
	"github.com/stretchr/testify/require"
)

const (
	cmdInit       = "init"
	cmdList       = "list"
	cmdStatus     = "status"
	cmdEdit       = "edit"
	profZai       = "zai"
	profZaiName   = "z.ai"
	profWork      = "work"
	modelGLMFlash = "glm-flash"
)

func TestCommandInit_CreatesProviders(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	var out bytes.Buffer

	code := cli.Execute([]string{cmdInit}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "Created")
	require.FileExists(t, sp.Config.ProvidersPath())
}

func TestCommandInit_SecondRunSuggestsForce(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, os.WriteFile(sp.Config.ProvidersPath(), []byte(`{"version": 3, "profiles": {}}`), 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdInit}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "already exists")
	require.Contains(t, out.String(), "--force")
}

func TestCommandInit_ForceRegenerates(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, os.WriteFile(sp.Config.ProvidersPath(),
		[]byte(`{"version": 3, "daemon": {"port": 1, "auth_token": "old"}, "profiles": {}}`), 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdInit, "--force"}, &out)

	require.Equal(t, 0, code)
	raw, err := os.ReadFile(sp.Config.ProvidersPath())
	require.NoError(t, err)
	// the regenerated file is the current schema: no version, no daemon
	// token, no removed fields, the map under "providers" (never the legacy
	// "profiles" key); the openai template's credential placeholder is the
	// only auth_token present
	require.NotContains(t, string(raw), `"version":`)
	require.NotContains(t, string(raw), `"port": 1`)
	require.NotContains(t, string(raw), `"api_key"`)
	require.NotContains(t, string(raw), `"profiles"`)
	require.Contains(t, string(raw), `"providers"`)

	// the openai template's credential placeholder moved to auth_token (the
	// only credential field)
	p, err := config.LoadProviders(sp.Config.ProvidersPath())
	require.NoError(t, err)
	require.Equal(t, "<sk-...>", p.Providers.Get("openai").AuthToken)
}

func writeProviders(t *testing.T, path string, keysInOrder []string) {
	t.Helper()
	// an ephemeral port: the default 4567 is machine-global — a live daemon
	// may be serving on it while tests run, and a use test's Stop must not
	// reach it (the ownership gate refuses; verified live 2026-11-09)
	p := &models.Providers{Daemon: &models.Daemon{Port: freePort(t)}}
	for _, k := range keysInOrder {
		p.Providers.Set(k, &models.Profile{
			Name:     "name-" + k,
			Protocol: models.ProtocolAnthropic,
			Models: []models.Model{
				{ID: k + "-model", Label: "Model " + k, Default: true},
				{ID: k + "-alt"},
			},
		})
	}
	require.NoError(t, config.SaveProviders(path, p))
}

func TestCommandList_OrdersByFile(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp.Config.ProvidersPath(), []string{profZai, "acme", "copilot"})

	var out bytes.Buffer
	code := cli.Execute([]string{cmdList}, &out)

	require.Equal(t, 0, code)
	lines := out.String()
	zaiPos := strings.Index(lines, profZai)
	acmePos := strings.Index(lines, "acme")
	copilotPos := strings.Index(lines, "copilot")
	require.Less(t, zaiPos, acmePos)
	require.Less(t, acmePos, copilotPos)
	require.Contains(t, lines, "Model "+profZai, "the model row shows the label, not the id")
	require.Contains(t, lines, "default")
}

// A modelless provider renders the defaults hint instead of model rows.
func TestCommandList_ModellessHint(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	p := &models.Providers{}
	p.Providers.Set("bare", &models.Profile{Name: "No models", Protocol: models.ProtocolAnthropic})
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	var out bytes.Buffer

	code := cli.Execute([]string{cmdList}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "(no models — Claude Code defaults)")
}

func TestCommandList_NoProvidersHint(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, os.WriteFile(sp.Config.ProvidersPath(), []byte(`{"version": 3, "profiles": {}}`), 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdList}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "ccx init")
}

func TestCommandStatus_WithState(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp.Config.ProvidersPath(), []string{profZai})
	require.NoError(t, jsonfile.WriteAtomicJSON(sp.Config.StatePath(),
		models.State{Provider: profZai, Model: "zai-model", Updated: "2026-11-05T10:00:00Z"}, 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdStatus}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), profZai)
	require.Contains(t, out.String(), "zai-model")
	require.Contains(t, out.String(), "name-zai")
}

func TestCommandStatus_NoState(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp.Config.ProvidersPath(), []string{profZai})

	var out bytes.Buffer
	code := cli.Execute([]string{cmdStatus}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "No active provider")
}

func TestCommandStatus_UnknownProfileInState(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp.Config.ProvidersPath(), []string{profZai})
	require.NoError(t, jsonfile.WriteAtomicJSON(sp.Config.StatePath(), models.State{Provider: "gone", Model: "m"}, 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdStatus}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "gone")
}

func TestCommandEdit_OpensEditor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executes the platform's real opener/editor")
	}

	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp.Config.ProvidersPath(), []string{profZai})
	t.Setenv("EDITOR", "/usr/bin/true")

	var out bytes.Buffer
	code := cli.Execute([]string{cmdEdit}, &out)

	require.Equal(t, 0, code)
}

func TestCommandEdit_MissingFileFails(t *testing.T) {
	suite_provider.NewProvider(t) // sandbox without providers.json
	t.Setenv("EDITOR", "/usr/bin/true")

	var out bytes.Buffer
	code := cli.Execute([]string{cmdEdit}, &out)

	require.NotEqual(t, 0, code)
}

func TestCommand_MissingProvidersInitHint(t *testing.T) {
	suite_provider.NewProvider(t) // sandbox without providers.json

	var out bytes.Buffer
	code := cli.Execute([]string{cmdList}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "ccx init")
}

// A corrupt providers.json must surface its real error and exit non-zero —
// the "not found — run ccx init" hint here sends the user straight to
// `ccx init --force`, which replaces the file and destroys their credentials.
func TestCommandList_CorruptProvidersFails(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	require.NoError(t, os.WriteFile(sp.Config.ProvidersPath(), []byte(`{"providers":`), 0o600))

	var out bytes.Buffer
	code := cli.Execute([]string{cmdList}, &out)

	require.Equal(t, 1, code)
	require.Contains(t, out.String(), "providers.json")
	require.NotContains(t, out.String(), "ccx init")
}

func TestServe_RequiresProvider(t *testing.T) {
	suite_provider.NewProvider(t) // sandbox: a broken config must not matter

	var out bytes.Buffer
	code := cli.Execute([]string{"serve"}, &out)

	require.Equal(t, 1, code)
	require.Contains(t, out.String(), flagProvider)
}

func TestServe_FlagParsing(t *testing.T) {
	opts, err := cli.ParseServeForTest([]string{flagProvider, profWork, "--port", "4600", "--daemon"})
	require.NoError(t, err)
	require.Equal(t, profWork, opts.Provider)
	require.Equal(t, 4600, opts.Port)
	require.False(t, opts.Debug)
}

func TestServe_FlagParsing_Debug(t *testing.T) {
	opts, err := cli.ParseServeForTest([]string{flagProvider, profWork, "--debug"})
	require.NoError(t, err)
	require.True(t, opts.Debug)
}

func TestServe_FlagParsing_UnknownFlagFails(t *testing.T) {
	_, err := cli.ParseServeForTest([]string{flagProvider, profWork, "--nonsense"})
	require.Error(t, err)
}

// --port gets the same bounds as the env knob (Config.Validate bounds
// CCX_PORT to 0..65535): a bad value must fail with a clear message, not an
// opaque net.Listen bind error after the logger and lock are already up.
func TestServe_FlagParsing_PortOutOfRangeFails(t *testing.T) {
	for _, bad := range []string{"70000", "-1", "65536"} { //nolint:paralleltest // table shares nothing
		_, err := cli.ParseServeForTest([]string{flagProvider, profWork, "--port", bad})
		require.Error(t, err, "port %s must be rejected", bad)
	}
	opts, err := cli.ParseServeForTest([]string{flagProvider, profWork, "--port", "0"})
	require.NoError(t, err)
	require.Equal(t, 0, opts.Port) // 0 = resolve (CCX_PORT > daemon.port > 4567)
}
