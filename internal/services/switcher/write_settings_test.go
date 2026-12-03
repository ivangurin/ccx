package switcher_test

import (
	"context"
	"os"
	"runtime"
	"testing"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/stretchr/testify/require"
)

// A switch pretty-prints settings.json (owner decision 2026-11-28 — the old
// byte-for-byte formatting invariant is superseded): whitespace is normalized
// to a 2-space indent and a single trailing newline, while CONTENT survives —
// block/key order and the user's own keys/values are untouched, nothing is
// re-sorted or re-marshaled.
func TestApply_PreservesSettingsContent(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)

	// deliberately ugly input: minified
	in := `{"permissions":{"allow":["Bash(npm run test)"]},"env":{"API_TIMEOUT_MS":"3000000","ANTHROPIC_STALE_KEY":"old"},"model":"old-model","availableModels":["old-model"],"enforceAvailableModels":true}`
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(in), 0o600))

	_, err := sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)

	// the leftover enforceAvailableModels is wiped; availableModels carries
	// the FULL provider model list (the fixture's stale ["old-model"] list
	// is replaced in place); the fixture provider carries no flag params —
	// their env vars stay out of the block
	want := `{
  "permissions": {
    "allow": [
      "Bash(npm run test)"
    ]
  },
  "env": {
    "API_TIMEOUT_MS": "3000000",
    "ANTHROPIC_AUTH_TOKEN": "k",
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:4567",
    "ANTHROPIC_DEFAULT_MODEL": "copilot-code-large",
    "ANTHROPIC_MODEL": "copilot-code-large",
    "CLAUDE_CODE_AUTO_MODE_SERVER": "0"
  },
  "model": "copilot-code-large",
  "availableModels": [
    "copilot-code-large"
  ]
}
`
	got, err := os.ReadFile(sp.Config.SettingsPath())
	require.NoError(t, err)
	require.Equal(t, want, string(got))

	// a second switch is formatting-stable: the canonical form is a fixpoint
	before := string(got)
	_, err = sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)
	got, err = os.ReadFile(sp.Config.SettingsPath())
	require.NoError(t, err)
	require.Equal(t, before, string(got))
}

// A settings.json left over from the old multi-mapping pin (haiku/sonnet/
// opus/… all pointing at a model) is cleaned on the next switch: only
// ANTHROPIC_MODEL survives, the rest is wiped.
func TestApply_RemovesLegacyPinnedKeys(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{
		"env": {
			"ANTHROPIC_MODEL": "old",
			"ANTHROPIC_DEFAULT_MODEL": "old",
			"ANTHROPIC_DEFAULT_HAIKU_MODEL": "old",
			"ANTHROPIC_DEFAULT_SONNET_MODEL": "old",
			"ANTHROPIC_DEFAULT_OPUS_MODEL": "old",
			"ANTHROPIC_DEFAULT_FABLE_MODEL": "old",
			"ANTHROPIC_SMALL_FAST_MODEL": "old"
		}
	}`), 0o600))

	_, err := sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "copilot-code-large", env["ANTHROPIC_MODEL"])
	for _, key := range legacyPinnedKeys {
		require.NotContains(t, env, key, key)
	}
}

// Always-env: the single CLAUDE_CODE_* flag ccx guarantees on every switch —
// added only when missing, a value the user set by hand survives untouched.
// The traffic/teams vars are NOT always-env anymore: they are provider-level
// facts (disable_nonessential_traffic / experimental_agent_teams) and stay
// out of the block when the provider carries no flags.
func TestApply_AlwaysEnvAdded(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)

	_, err := sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "0", env["CLAUDE_CODE_AUTO_MODE_SERVER"])
	require.NotContains(t, env, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "the provider carries no flag — the var stays out")
	require.NotContains(t, env, "CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS")
}

func TestApply_AlwaysEnvNotOverwritten(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{
		"env": {
			"CLAUDE_CODE_AUTO_MODE_SERVER": "1"
		}
	}`), 0o600))

	_, err := sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "1", env["CLAUDE_CODE_AUTO_MODE_SERVER"], "the user's own value is not overwritten")
}

// disable_nonessential_traffic / experimental_agent_teams — provider-level
// facts: true pins the env var to "1" (a manual value is overwritten — the
// key is ccx-owned now); false or absent keeps the key out of the block and
// wipes an existing value on the next switch (a leftover from the old
// always-env dies too). Both switch paths write them (acme is the daemon
// path, zai the direct one).
func TestApply_ProviderEnvFlags(t *testing.T) {
	sw, _, sp := newTestSwitcher(t)
	// manual values left over from the old always-env era
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{
		"env": {"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "0"}
	}`), 0o600))

	p, err := config.LoadProviders(sp.Config.ProvidersPath())
	require.NoError(t, err)
	zai := p.Providers.Get("zai")
	zai.DisableNonessentialTraffic = true
	acme := p.Providers.Get("acme")
	acme.DisableNonessentialTraffic = true
	acme.ExperimentalAgentTeams = true
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))

	// daemon path: the manual "0" is overwritten, the missing team flag added
	_, err = sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)
	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "1", env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"], "ccx owns the key — the manual value dies")
	require.Equal(t, "1", env["CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS"])

	// direct path writes the flags too
	_, err = sw.Apply(context.Background(), "zai", "")
	require.NoError(t, err)
	env = settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "1", env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"])
	require.NotContains(t, env, "CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS", "zai carries no teams flag")

	// flags dropped → both keys wiped on the next switch (not add-only)
	p, err = config.LoadProviders(sp.Config.ProvidersPath())
	require.NoError(t, err)
	p.Providers.Get("zai").DisableNonessentialTraffic = false
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	_, err = sw.Apply(context.Background(), "zai", "")
	require.NoError(t, err)
	env = settingsEnv(t, sp.Config.SettingsPath())
	require.NotContains(t, env, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC")
	require.NotContains(t, env, "CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS")
}

func TestApply_OneTimeBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows chmod toggles only the read-only bit — perms parity is a unix invariant")
	}

	sw, _, sp := newTestSwitcher(t)
	original := readSettings(t, sp.Config.SettingsPath())

	_, err := sw.Apply(context.Background(), "zai", "")
	require.NoError(t, err)

	// the first switch freezes the original: fixed name, 0600, byte-for-byte
	info, err := os.Stat(sp.Config.SettingsBackupPath())
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	require.Equal(t, original, readSettings(t, sp.Config.SettingsBackupPath()))

	// a later switch finds the backup on disk and leaves the original frozen
	_, err = sw.Apply(context.Background(), "acme", "")
	require.NoError(t, err)
	require.Equal(t, original, readSettings(t, sp.Config.SettingsBackupPath()))
}
