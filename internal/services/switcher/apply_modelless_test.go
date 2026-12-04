// Modelless-provider tests: a profile without models pins nothing
// model-related — Claude Code runs its own default lineup
// (docs/superpowers/specs/2026-12-03-modelless-providers-design.md).
// These sandboxes seed no state.json, so they exercise the FULL-apply arm
// of the key-swap condition (2026-12-04 preserve spec): no current provider
// on record ⇒ everything dies as before.
package switcher_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	suite_provider "github.com/ivangurin/ccx/internal/pkg/suite/provider"
	"github.com/ivangurin/ccx/internal/services/switcher"
	"github.com/stretchr/testify/require"
)

// modellessLeftovers — settings.json seeded with the model-related leftovers
// a previous pinned provider may have left (the previous credential, the
// selected-model and subagent pins, the pin pair, the effort map): the
// switch must delete the pin pair and modelSettings, wipe the pinned env,
// keep user keys.
const modellessLeftovers = `{
	"env": {
		"API_TIMEOUT_MS": "3000000",
		"ANTHROPIC_STALE_KEY": "old",
		"ANTHROPIC_AUTH_TOKEN": "old-token",
		"ANTHROPIC_MODEL": "glm-old",
		"CLAUDE_CODE_SUBAGENT_MODEL": "old-sub"
	},
	"model": "old-model",
	"availableModels": ["old-model"],
	"enforceAvailableModels": true,
	"modelSettings": {"old-model": {"effortLevel": "high"}},
	"permissions": {"allow": ["Bash"]}
}`

func newModellessDirect(t *testing.T) (*switcher.Service, *daemonRec, *suite_provider.Provider) {
	t.Helper()
	sw, rec, sp := newDirectSwitcher(t, func(p *models.Profile) {
		p.BaseURL = "https://api.anthropic.com"
		p.Models = nil // the mode: no models — Claude Code's default lineup
	})
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(modellessLeftovers), 0o600))

	return sw, rec, sp
}

// The direct path: base_url only, NO credential var (Claude Code
// authenticates with its own account), pin pair deleted, pinned env wiped,
// user keys kept, state carries an empty model. No state.json is seeded, so
// this pins the FULL-apply arm of the 2026-12-04 key-swap condition — a
// preserve switch (both providers modelless anthropic, current on record)
// would keep these keys instead.
func TestApply_Modelless_DirectPinsNothing(t *testing.T) {
	sw, rec, sp := newModellessDirect(t)

	out, err := sw.Apply(context.Background(), "p", "")
	require.NoError(t, err)
	require.Contains(t, out, "direct")
	require.NotContains(t, out, "model")

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "https://api.anthropic.com", env["ANTHROPIC_BASE_URL"])
	require.NotContains(t, env, "ANTHROPIC_AUTH_TOKEN", "no auth_token of its own, the previous provider's token wiped — Claude Code's own account authenticates")
	require.NotContains(t, env, "ANTHROPIC_API_KEY")
	for _, key := range switcher.PinnedKeysForTest() {
		require.NotContains(t, env, key, key)
	}
	require.NotContains(t, env, "CLAUDE_CODE_SUBAGENT_MODEL", "the previous provider's subagent pin is managed — wiped")
	require.NotContains(t, env, "ANTHROPIC_STALE_KEY")
	require.Equal(t, "3000000", env["API_TIMEOUT_MS"], "user keys survive")

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.NotContains(t, top, "model")
	require.NotContains(t, top, "availableModels")
	require.NotContains(t, top, "enforceAvailableModels")
	require.NotContains(t, top, "modelSettings", "the previous provider's effort map dies wholesale")
	require.Contains(t, string(top["permissions"]), "Bash", "foreign blocks survive")

	st := readState(t, sp.Config.StatePath())
	require.Equal(t, "p", st.Provider)
	require.Empty(t, st.Model)

	require.Empty(t, rec.calls) // direct: no daemon round-trip
	require.Equal(t, 1, rec.stops)
}

// An explicit model id on a modelless provider is a hard error — nothing
// written anywhere.
func TestApply_Modelless_ExplicitModelArgStillErrors(t *testing.T) {
	sw, _, sp := newModellessDirect(t)
	before := readSettings(t, sp.Config.SettingsPath())

	_, err := sw.Apply(context.Background(), "p", "m1")
	require.ErrorContains(t, err, "not found")
	require.Equal(t, before, readSettings(t, sp.Config.SettingsPath()))
	require.NoFileExists(t, sp.Config.StatePath())
}

// The daemon path (translated protocol): same no-pins semantics, unchanged
// restart choreography.
func TestApply_Modelless_DaemonPathPinsNothing(t *testing.T) {
	sw, rec, sp := newTestSwitcher(t)
	p, err := config.LoadProviders(sp.Config.ProvidersPath())
	require.NoError(t, err)
	p.Providers.Get("acme").Models = nil
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))

	out, err := sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)
	require.NotContains(t, out, "model")

	require.Equal(t, []string{"acme:4567"}, rec.calls)
	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "http://127.0.0.1:4567", env["ANTHROPIC_BASE_URL"])
	require.Equal(t, "k", env["ANTHROPIC_AUTH_TOKEN"])
	for _, key := range switcher.PinnedKeysForTest() {
		require.NotContains(t, env, key, key)
	}

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.NotContains(t, top, "model")
	require.NotContains(t, top, "availableModels")
	require.NotContains(t, top, "enforceAvailableModels")

	st := readState(t, sp.Config.StatePath())
	require.Equal(t, "acme", st.Provider)
	require.Empty(t, st.Model)
}

// A provider WITH models but none default-flagged keeps the exact old error
// on an empty model arg — the loosened resolution must not swallow it.
func TestApply_NoDefaultFlaggedStillErrors(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)
	p, err := config.LoadProviders(sp.Config.ProvidersPath())
	require.NoError(t, err)
	zai := p.Providers.Get("zai")
	zai.Models[0].Default = false
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	before := readSettings(t, sp.Config.SettingsPath())

	_, err = sw.Apply(context.Background(), "zai", "")
	require.ErrorContains(t, err, "has no default model — specify one: ccx zai <model>")
	require.Equal(t, before, readSettings(t, sp.Config.SettingsPath()))
	require.NoFileExists(t, sp.Config.StatePath())
}
