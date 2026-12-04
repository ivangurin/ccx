# Anthropic Key-Swap Preserve Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a switch between two `protocol: anthropic` providers that both carry no `models` (state.json-verified) changes ONLY `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN` in settings.json — the model pins, `modelSettings` and every other key survive.

**Architecture:** a `preserve` branch on the direct path. `applyLocked` computes a boolean predicate (`keySwapPreserve`: target is anthropic-modelless AND the state.json provider resolves to an anthropic-modelless entry in the same providers.json snapshot); when true, `applyDirect` hands over to `applyDirectPreserve`, which patches exactly the two credential keys through a new `writeSettingsPreserve` operation (LoadSettings → backup → PatchEnv → PrettyPrint → WriteAtomicRaw) instead of the full env-rebuild pipeline. Any predicate miss falls back to today's destructive full apply.

**Tech Stack:** Go 1.27, testify `require`, the suite provider sandbox (`suite_provider.NewProvider(t)`), mockery daemon mock via `wireDaemon`.

**Spec:** `docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md`

## Global Constraints

- External test packages only: new tests live in `package switcher_test`; unexported production symbols are reached only through `Apply` + file reads (no new `export_test.go` seams needed).
- One file per operation (house convention): `apply_preserve.go` (condition + preserve orchestration + the two env-key consts), `write_settings_preserve.go` (the write op); tests in `apply_preserve_test.go`.
- The full apply's observable behavior is unchanged everywhere else — existing tests must pass without assertion edits (only comment updates allowed).
- goconst flags a literal's 4th occurrence (min-occurrences: 4, `tests: true`): any NEW production/test line naming `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN` goes through the package consts (`baseURLEnvKey`/`authTokenEnvKey` in production; `testBaseURLKey`/`testAuthTokenKey` in the test file).
- Coverage ≥ 80% (`make test`), `make lint` clean on staged files (pre-commit hook runs it), `gofumpt` formatting.
- All artifacts in English; commits carry no `Co-Authored-By` trailer.
- Tests never touch the live `~/.ccx`/`~/.claude` — everything through the suite sandbox. The fixture may name daemon.port 4567 in providers.json (a mock daemon, no listener — existing `newTestSwitcher` precedent), but must not spawn real listeners.

## Review Focus

1. settings.json with NO `env` block at all — a preserve switch must still land the two keys (PatchEnv builds the block) and leave foreign top-level keys intact. → Task 1, `TestApply_KeySwapPreserve_BuildsEnvBlock`.
2. state.json present but useless — provider key empty, or the named provider gone from providers.json — must yield the FULL apply, never preserve. → Task 2 table (`empty provider key`, `current gone`).
3. Env-reference `auth_token` (`$NAME`) on the target: the preserve path must receive the EXPANDED value (expansion happens in `applyLocked` before any branch) and an unset variable must hard-fail with settings.json untouched. → Task 2, `TestApply_KeySwapPreserve_EnvRefToken`.
4. A pre-existing one-time `settings.json.bak` must never be rewritten by a preserve switch (O_EXCL create-once holds on this path too). → Task 2, `TestApply_KeySwapPreserve_KeepsOneTimeBackup`.
5. Corrupt (non-JSON) state.json must fail the PREDICATE silently — the switch proceeds as a normal full apply, no error surfaces. → Task 2 table (`corrupt state`).

---

## File Structure

- Create `internal/services/switcher/apply_preserve.go` — the two env-key consts, the `keySwapPreserve` predicate, the `applyDirectPreserve` orchestration.
- Create `internal/services/switcher/write_settings_preserve.go` — the surgical two-key write operation.
- Modify `internal/services/switcher/apply_locked.go` — compute `preserve`, pass it into `applyDirect`.
- Modify `internal/services/switcher/apply_direct.go` — accept `preserve`, hoist the base_url check out of `directEnv` (whose error return dies), branch to the preserve orchestration.
- Create `internal/services/switcher/apply_preserve_test.go` — fixture + preserve-arm tests (Task 1), full-apply-arm/boundary tests (Task 2).
- Modify `internal/services/switcher/apply_modelless_test.go` — comments only (these tests now pin the "no state.json ⇒ full apply" arm).
- Modify `CLAUDE.md` — the modelless invariant gains the preserve carve-out (Task 3).

---

### Task 1: The preserve path (condition + write op + wiring) and its happy-path tests

**Files:**
- Create: `internal/services/switcher/apply_preserve.go`
- Create: `internal/services/switcher/write_settings_preserve.go`
- Modify: `internal/services/switcher/apply_locked.go` (the anthropic branch, ~line 61-63)
- Modify: `internal/services/switcher/apply_direct.go` (signature, hoisted check, `directEnv`)
- Test: `internal/services/switcher/apply_preserve_test.go`

**Interfaces:**
- Consumes: `models.LoadSettings(path) (*Settings, error)`, `(*Settings).PatchEnv(stale []string, fresh map[string]string) error`, `(*Settings).PrettyPrint() error`, `(*Settings).Bytes() []byte`, `backupSettings(cfg, settings) error` (all existing); `jsonfile.ReadJSON(path, *models.State)` (the `rollbackDaemon.go:17` precedent); `models.Providers.Get(key) *Profile`; `s.cfg.StatePath()`, `s.writeState(profileKey, model string)`, `s.daemon.Stop(ctx)`.
- Produces: `func (s *Service) keySwapPreserve(providers *models.Providers, next *models.Profile) bool`; `func (s *Service) applyDirectPreserve(ctx context.Context, profile *models.Profile, profileKey string) (string, error)`; `func (s *Service) writeSettingsPreserve(changes map[string]string, removals []string) error`; consts `baseURLEnvKey`, `authTokenEnvKey`; `applyDirect` gains a 5th param `preserve bool`; `directEnv` loses its error return (`func directEnv(profile *models.Profile, model *models.Model) map[string]string`).

- [ ] **Step 1: Write the failing tests**

Create `internal/services/switcher/apply_preserve_test.go`:

```go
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
	testBaseURLKey   = "ANTHROPIC_BASE_URL"
	testAuthTokenKey = "ANTHROPIC_AUTH_TOKEN"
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
	require.Equal(t, "tok-b", env[testAuthTokenKey])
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
	require.NotContains(t, env, testAuthTokenKey)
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
		testBaseURLKey:   "https://up-b",
		testAuthTokenKey: "tok-b",
	}, env)

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
	require.JSONEq(t, `"old-model"`, string(top["model"]))
	require.Contains(t, string(top["permissions"]), "Bash")
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/services/switcher/ -run TestApply_KeySwapPreserve -count=1`
Expected: FAIL — today the a→b switch runs the full destructive apply, so `TestApply_KeySwapPreserve_OnlyCredentialMoves` (and the other three) die on the surviving-pin assertions (`"old-model"` etc.).

- [ ] **Step 3: Implement**

`internal/services/switcher/apply_preserve.go`:

```go
package switcher

import (
	"context"
	"fmt"

	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

const (
	baseURLEnvKey   = "ANTHROPIC_BASE_URL"
	authTokenEnvKey = "ANTHROPIC_AUTH_TOKEN"
)

// keySwapPreserve — whether this switch is a pure anthropic key swap: the
// target AND the recorded current provider (state.json, resolved in the same
// providers.json snapshot the switch loaded) are both protocol-anthropic
// providers with no models. The owner keeps several Anthropic keys as
// several such providers; hitting one key's rate limit moves to the next —
// a credential exchange that must not act like a model decision
// (docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md).
// Any miss — absent/corrupt state, unknown, translated or gained-models
// current — is a normal full apply: foreign pins must die (the 2026-12-03
// modelless invariant stays in force everywhere else).
func (s *Service) keySwapPreserve(providers *models.Providers, next *models.Profile) bool {
	if next.Protocol != models.ProtocolAnthropic || len(next.Models) != 0 {
		return false
	}
	var state models.State
	if err := jsonfile.ReadJSON(s.cfg.StatePath(), &state); err != nil || state.Provider == "" {
		return false
	}
	cur := providers.Providers.Get(state.Provider)

	return cur != nil && cur.Protocol == models.ProtocolAnthropic && len(cur.Models) == 0
}

// applyDirectPreserve — the credential exchange: exactly the two keys move
// (PatchEnv replaces them in place; nothing else in the file is touched —
// no stale sweep, no provider flags, no always-env, no model facts); a
// token-less target still REMOVES the previous token (keeping it would keep
// serving the rate-limited key). Backup-once, pretty-print and the atomic
// write ride the same helpers as the full path. Committed, the daemon is
// stopped best-effort like any direct switch.
func (s *Service) applyDirectPreserve(
	ctx context.Context,
	profile *models.Profile,
	profileKey string,
) (string, error) {
	changes := map[string]string{baseURLEnvKey: profile.BaseURL}
	var removals []string
	if profile.AuthToken == "" {
		removals = append(removals, authTokenEnvKey)
	} else {
		changes[authTokenEnvKey] = profile.AuthToken
	}
	if err := s.writeSettingsPreserve(changes, removals); err != nil {
		return "", err
	}
	if err := s.writeState(profileKey, ""); err != nil {
		return "", err
	}

	out := fmt.Sprintf("Switched: %s · %s (direct)", profile.Name, profile.BaseURL)
	if err := s.daemon.Stop(ctx); err != nil {
		out += fmt.Sprintf("\nnote: the daemon is still running: %v (ccx stop)", err)
	}

	return out, nil
}
```

`internal/services/switcher/write_settings_preserve.go`:

```go
package switcher

import (
	"fmt"

	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

// writeSettingsPreserve — the key-swap write: backup → surgical env patch
// limited to `changes` (replaced in place / appended) and `removals`
// (deleted) → pretty-print. Deliberately NOT the full writeSettings
// pipeline: no stale sweep, no provider flags, no always-env, no model
// facts — the preserve contract is that nothing but the credential keys
// moves. Everything else (key order, user blocks, whitespace policy via the
// trailing PrettyPrint) follows the same rules as writeSettings.
func (s *Service) writeSettingsPreserve(changes map[string]string, removals []string) error {
	settings, err := models.LoadSettings(s.cfg.SettingsPath())
	if err != nil {
		return fmt.Errorf("ccx: no %s — it is created by the first run of Claude Code", s.cfg.SettingsPath())
	}

	if err := backupSettings(s.cfg, settings); err != nil {
		return err
	}
	if err := settings.PatchEnv(removals, changes); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := settings.PrettyPrint(); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := jsonfile.WriteAtomicRaw(s.cfg.SettingsPath(), settings.Bytes(), 0o600); err != nil {
		return fmt.Errorf("ccx: writing settings.json: %w", err)
	}

	return nil
}
```

`internal/services/switcher/apply_locked.go` — compute the flag before the anthropic branch (the predicate self-guards on the target's protocol, so the translated path can never see it true):

```go
	preserve := s.keySwapPreserve(providers, profile)
	if profile.Protocol == models.ProtocolAnthropic {
		return s.applyDirect(ctx, profile, profileKey, model, preserve)
	}
```

`internal/services/switcher/apply_direct.go` — new signature with the hoisted base_url check (the exact combined error text of today's `directEnv`-error + wrap), the preserve branch, and `directEnv` reduced to a map builder using the package consts:

```go
func (s *Service) applyDirect(
	ctx context.Context,
	profile *models.Profile,
	profileKey string,
	model *models.Model,
	preserve bool,
) (string, error) {
	if profile.BaseURL == "" {
		return "", fmt.Errorf(
			"ccx: provider %s has no base_url — add it to providers.json"+
				" — settings.json untouched, you stay on the previous provider", profile.Name)
	}
	if preserve {
		return s.applyDirectPreserve(ctx, profile, profileKey)
	}

	env := directEnv(profile, model)
	// ... rest of today's body unchanged ...
}

// directEnv — the env block for a direct anthropic profile: ...
func directEnv(profile *models.Profile, model *models.Model) map[string]string {
	env := map[string]string{}
	env[baseURLEnvKey] = profile.BaseURL
	if profile.AuthToken != "" {
		env[authTokenEnvKey] = profile.AuthToken
	}
	pinModel(env, profile, model)

	return env
}
```

- [ ] **Step 4: Run the switcher suite**

Run: `go test ./internal/services/switcher/... -count=1`
Expected: PASS — the four new tests green, every existing test untouched and green (`TestApply_DirectNoBaseURL` still passes: same error text; the modelless tests still pin the full apply: their sandboxes have no state.json).

- [ ] **Step 5: Commit**

```bash
git add internal/services/switcher/apply_preserve.go internal/services/switcher/write_settings_preserve.go \
  internal/services/switcher/apply_locked.go internal/services/switcher/apply_direct.go \
  internal/services/switcher/apply_preserve_test.go
git commit -m "feat: key swap between modelless anthropic providers preserves all non-credential settings"
```

---

### Task 2: Pin the full-apply arms and the boundaries (tests + comment updates)

All tests here are GREEN against Task 1's code — they pin the fallback arms and boundaries the spec demands, not new behavior. TDD's red-green happened in Task 1.

**Files:**
- Modify: `internal/services/switcher/apply_preserve_test.go` (append)
- Modify: `internal/services/switcher/apply_modelless_test.go` (comments only)

**Interfaces:**
- Consumes: Task 1's `newKeySwapSwitcher`, `keySwapState`, `testBaseURLKey`, `testAuthTokenKey`.

- [ ] **Step 1: Append the fallback-arm table test and boundary tests to `apply_preserve_test.go`**

```go
// requireFullModellessApply — today's destructive modelless semantics: the
// pin pair and modelSettings deleted, the pinned/stale env wiped, the two
// credential keys fresh (the target "b" values).
func requireFullModellessApply(t *testing.T, path string) {
	t.Helper()
	env := settingsEnv(t, path)
	require.Equal(t, "https://up-b", env[testBaseURLKey])
	require.Equal(t, "tok-b", env[testAuthTokenKey])
	for _, key := range switcher.PinnedKeysForTest() {
		require.NotContains(t, env, key, key)
	}
	require.NotContains(t, env, "CLAUDE_CODE_SUBAGENT_MODEL")
	require.NotContains(t, env, "ANTHROPIC_STALE_KEY")
	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readSettings(t, path)), &top))
	require.NotContains(t, top, "model")
	require.NotContains(t, top, "availableModels")
	require.NotContains(t, top, "modelSettings")
}

// Every arm the preserve condition rejects lands on today's full apply —
// silently (a corrupt/absent state is not an error). The translated-target
// arm needs no test: applyLocked only consults preserve on the anthropic
// branch, and the predicate returns false for a non-anthropic target.
func TestApply_KeySwapFullApply_ConditionArms(t *testing.T) {
	testCases := []struct {
		name      string
		stateJSON string
		mutate    func(p *models.Providers)
	}{
		{"no state file", "", nil},
		{"corrupt state", "{not json", nil},
		{"empty provider key", `{"provider":""}`, nil},
		{"current gone from providers.json", keySwapState("ghost"), nil},
		{"translated current", keySwapState("acme"), func(p *models.Providers) {
			p.Providers.Set("acme", &models.Profile{
				Name:      "Acme",
				Protocol:  models.ProtocolOpenAI,
				BaseURL:   "https://gw",
				AuthToken: "k",
				Models:    []models.Model{{ID: "big", Default: true}},
			})
		}},
		{"current gained models", keySwapState("a"), func(p *models.Providers) {
			p.Providers.Get("a").Models = []models.Model{{ID: "m1", Default: true}}
		}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			sw, rec, sp := newKeySwapSwitcher(t, tc.stateJSON, tc.mutate)

			out, err := sw.Apply(context.Background(), "b", "")
			require.NoError(t, err)
			require.Contains(t, out, "direct")
			requireFullModellessApply(t, sp.Config.SettingsPath())
			require.Empty(t, rec.calls) // anthropic target: direct, no restart
			require.Equal(t, 1, rec.stops)
		})
	}
}

// The one-time backup is create-once: a preserve switch must never rewrite
// a frozen original.
func TestApply_KeySwapPreserve_KeepsOneTimeBackup(t *testing.T) {
	sw, _, sp := newKeySwapSwitcher(t, keySwapState("a"), nil)
	sentinel := []byte("frozen original")
	require.NoError(t, os.WriteFile(sp.Config.SettingsBackupPath(), sentinel, 0o600))

	_, err := sw.Apply(context.Background(), "b", "")
	require.NoError(t, err)

	got, err := os.ReadFile(sp.Config.SettingsBackupPath())
	require.NoError(t, err)
	require.Equal(t, sentinel, got)
}

// Credential env references expand at switch time on the preserve path too
// (the expansion happens in applyLocked, before the branch); an unset
// variable hard-fails with settings.json untouched.
func TestApply_KeySwapPreserve_EnvRefToken(t *testing.T) {
	t.Run("expands before the preserve write", func(t *testing.T) {
		sw, _, sp := newKeySwapSwitcher(t, keySwapState("a"), func(p *models.Providers) {
			p.Providers.Get("b").AuthToken = "$CCX_TOK"
		})
		t.Setenv("CCX_TOK", "live-tok")

		_, err := sw.Apply(context.Background(), "b", "")
		require.NoError(t, err)

		env := settingsEnv(t, sp.Config.SettingsPath())
		require.Equal(t, "live-tok", env[testAuthTokenKey])
		var top map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(readSettings(t, sp.Config.SettingsPath())), &top))
		require.JSONEq(t, `"old-model"`, string(top["model"]))
	})

	t.Run("unset variable fails with settings untouched", func(t *testing.T) {
		sw, _, sp := newKeySwapSwitcher(t, keySwapState("a"), func(p *models.Providers) {
			p.Providers.Get("b").AuthToken = "$CCX_TOK"
		})
		before := readSettings(t, sp.Config.SettingsPath())

		_, err := sw.Apply(context.Background(), "b", "")
		require.ErrorContains(t, err, "settings.json untouched")
		require.Equal(t, before, readSettings(t, sp.Config.SettingsPath()))
		require.NoFileExists(t, sp.Config.StatePath())
	})
}
```

- [ ] **Step 2: Update the modelless tests' comments**

In `apply_modelless_test.go`: extend the header comment (lines 1-3) and the `TestApply_Modelless_DirectPinsNothing` doc comment with one sentence each: these sandboxes seed no state.json, so they exercise the FULL-apply arm of the key-swap condition (2026-12-04 preserve spec) — no current provider on record ⇒ everything dies as before. No assertion changes.

- [ ] **Step 3: Run the whole switcher suite**

Run: `go test ./internal/services/switcher/... -count=1`
Expected: PASS (all new and existing tests).

- [ ] **Step 4: Commit**

```bash
git add internal/services/switcher/apply_preserve_test.go internal/services/switcher/apply_modelless_test.go
git commit -m "test: pin the full-apply arms and boundaries of the key-swap preserve condition"
```

---

### Task 3: CLAUDE.md invariant + full verification

**Files:**
- Modify: `CLAUDE.md` (the **Modelless providers** invariant bullet)

- [ ] **Step 1: Extend the Modelless providers invariant**

In the **Modelless providers** bullet, after the sentence ending "…no `ANTHROPIC_MODEL`/… env is written — the stale sweep wipes whatever the previous provider pinned.", append:

> EXCEPTION (2026-12-04, owner decision, spec
> docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md):
> anthropic → anthropic with BOTH providers modelless — the current one
> verified from state.json against the same providers.json snapshot — is a
> pure key swap (preserve mode): only `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN`
> move (a token-less target still drops the old token; no stale sweep, no
> always-env, no model facts — `model`/`availableModels`/`modelSettings` and
> every env pin survive); any condition miss (no/corrupt state, unknown,
> translated or gained-models current provider) falls back to the full
> destructive apply. Same-key re-switch preserves too.

- [ ] **Step 2: Full verification**

Run: `make test`
Expected: PASS, coverage ≥ 80%.

Run: `make lint-full`
Expected: clean (no findings).

Run: `go test ./... -count=1`
Expected: PASS tree-wide (the switcher change touches only the direct path; other packages unaffected).

- [ ] **Step 3: Commit**

```bash
git add CLAUDE.md
git commit -m "docs: CLAUDE.md — the modelless invariant's anthropic key-swap preserve carve-out"
```
