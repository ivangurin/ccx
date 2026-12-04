// Key-swap preserve tests: anthropic → anthropic with BOTH providers
// modelless is a pure credential exchange — only ANTHROPIC_BASE_URL and
// ANTHROPIC_AUTH_TOKEN move
// (docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md).
package switcher_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	suite_provider "github.com/ivangurin/ccx/internal/pkg/suite/provider"
	"github.com/ivangurin/ccx/internal/services/switcher"
	"github.com/stretchr/testify/require"
)

const (
	testBaseURLKey    = "ANTHROPIC_BASE_URL"
	testCredentialKey = "ANTHROPIC_AUTH_TOKEN" //nolint:gosec // the env VAR NAME, not a credential
)

// keySwapState — a canonical state.json body naming provider.
func keySwapState(provider string) string {
	return fmt.Sprintf(`{"provider":%q,"model":"","updated":"2026-12-04T00:00:00Z"}`, provider)
}

// newKeySwapSwitcher — two modelless anthropic providers "a"/"b";
// stateJSON ("" = no state file) is written verbatim to state.json; mutate
// tweaks the provider map before it is saved (extra providers, gained
// models, token-less targets). settings.json carries modellessLeftovers
// (the pins a full apply would destroy).
func newKeySwapSwitcher(
	t *testing.T,
	stateJSON string,
	mutate func(p *models.Providers),
) (*switcher.Service, *daemonRec, *suite_provider.Provider) {
	t.Helper()
	sp := suite_provider.NewProvider(t)

	p := &models.Providers{Daemon: &models.Daemon{Port: 4567}}
	p.Providers.Set("a", &models.Profile{
		Name:      "A",
		Protocol:  models.ProtocolAnthropic,
		BaseURL:   "https://up-a",
		AuthToken: "tok-a",
	})
	p.Providers.Set("b", &models.Profile{
		Name:      "B",
		Protocol:  models.ProtocolAnthropic,
		BaseURL:   "https://up-b",
		AuthToken: "tok-b",
	})
	if mutate != nil {
		mutate(p)
	}
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(modellessLeftovers), 0o600))
	if stateJSON != "" {
		require.NoError(t, os.WriteFile(sp.Config.StatePath(), []byte(stateJSON), 0o600))
	}

	rec := wireDaemon(sp.GetDaemonMock())

	return sp.GetSwitcherService(), rec, sp
}

// The core: a→b keeps every model fact and every foreign key verbatim —
// ONLY the two credential keys move; state flips to "b" with an empty model.
func TestApply_KeySwapPreserve_OnlyCredentialMoves(t *testing.T) {
	sw, rec, sp := newKeySwapSwitcher(t, keySwapState("a"), nil)

	out, err := sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)
	require.Contains(t, out, "Switched: B · https://up-b (direct)")

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "https://up-b", env[testBaseURLKey])
	require.Equal(t, "tok-b", env[testCredentialKey])
	// everything a full apply would wipe: survives verbatim
	require.Equal(t, "glm-old", env["ANTHROPIC_MODEL"])
	require.Equal(t, "old-sub", env["CLAUDE_CODE_SUBAGENT_MODEL"])
	require.Equal(t, "old", env["ANTHROPIC_STALE_KEY"], "no stale sweep on the preserve path")
	require.Equal(t, "3000000", env["API_TIMEOUT_MS"], "user keys survive")

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.JSONEq(t, `"old-model"`, string(top["model"]))
	require.JSONEq(t, `["old-model"]`, string(top["availableModels"]))
	require.JSONEq(t, `true`, string(top["enforceAvailableModels"]))
	require.Contains(t, string(top["modelSettings"]), "effortLevel")
	require.Contains(t, string(top["permissions"]), "Bash", "foreign blocks survive")

	st := readState(t, sp.Config.StatePath())
	require.Equal(t, "b", st.Provider)
	require.Empty(t, st.Model)

	require.Empty(t, rec.calls) // direct: no daemon round-trip
	require.Equal(t, 1, rec.stops)
}

// The token-less target (the "own Anthropic account" case): the limited
// key's token is STILL dropped — keeping it would keep serving the
// rate-limited credential. Everything else survives.
func TestApply_KeySwapPreserve_NoAuthTokenDropsOldToken(t *testing.T) {
	sw, _, sp := newKeySwapSwitcher(t, keySwapState("a"), func(p *models.Providers) {
		p.Providers.Get("b").AuthToken = ""
	})

	_, err := sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.NotContains(t, env, testCredentialKey)
	require.Equal(t, "https://up-b", env[testBaseURLKey])
	require.Equal(t, "glm-old", env["ANTHROPIC_MODEL"], "the model facts still survive")
}

// Re-switch to the SAME key: preserve again, and the canonical file is a
// fixpoint — the second apply is byte-identical.
func TestApply_KeySwapPreserve_SameKeyIsFixpoint(t *testing.T) {
	sw, _, sp := newKeySwapSwitcher(t, keySwapState("b"), nil)

	_, err := sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)
	first := readSettings(t, sp.Config.SettingsPath())

	_, err = sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)
	require.Equal(t, first, readSettings(t, sp.Config.SettingsPath()))

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.JSONEq(t, `"old-model"`, string(top["model"]))
}

// settings.json without an env block at all: PatchEnv builds one carrying
// exactly the two credential keys; foreign top-level keys survive.
func TestApply_KeySwapPreserve_BuildsEnvBlock(t *testing.T) {
	sw, _, sp := newKeySwapSwitcher(t, keySwapState("a"), nil)
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(),
		[]byte(`{"model":"old-model","permissions":{"allow":["Bash"]}}`), 0o600))

	_, err := sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, map[string]string{
		testBaseURLKey:    "https://up-b",
		testCredentialKey: "tok-b",
	}, env)

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.JSONEq(t, `"old-model"`, string(top["model"]))
	require.Contains(t, string(top["permissions"]), "Bash")
}
