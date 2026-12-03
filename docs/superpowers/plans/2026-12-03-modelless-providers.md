# Modelless Providers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A provider in providers.json without `models` switches end to end and pins nothing model-related — Claude Code runs its own default lineup (motivating case: the Anthropic account itself).

**Architecture:** Absence of `models` is the mode (schema unchanged). The switcher's model resolution becomes conditional (nil model ⇒ no pins); `writeSettings` gains a clear path (`Settings.ClearModelPins` deletes `model`/`availableModels`/`enforceAvailableModels` — ccx-owned wholesale); env side already self-cleans via staleEnvKeys/managed keys; cli menu/use/list and tester treat the empty list as valid.

**Tech Stack:** Go 1.27, testify require, suite provider (`suite_provider.NewProvider`), mockery (no new mocks needed).

**Spec:** `docs/superpowers/specs/2026-12-03-modelless-providers-design.md`

## Global Constraints

- All artifacts in English; commit style like history (`ccx: …`, `docs: …`), no `Co-Authored-By: Claude` trailer.
- Tests: testify `require`, external `_test` packages only, daemon-graph fixtures via `suite_provider.NewProvider(t)`, ephemeral ports only (never pin 4567 — machine-global, a live daemon's port).
- The two existing error texts stay byte-identical for providers WITH models: `ccx: provider %s has no default model — specify one: ccx %s <model>` and `ccx: model %s not found in provider %s (see ccx list)`.
- `state.json` format unchanged (bash-ccx 1:1); `model` may now be `""`.
- Coverage stays ≥80% (`make test`, `-coverpkg=./...`); `make lint` clean on changed files.

## Review Focus

1. Provider WITH models, none `default`-flagged, empty model arg — must still fail with the exact "has no default model" text; the resolution loosening must not turn this into a success. → `TestApply_NoDefaultFlaggedStillErrors` (Task 2), reworked `TestCommandUse_NoDefaultModel` (Task 3).
2. Modelless switch right after a pinned provider — settings `model`/`availableModels`/`enforceAvailableModels` must be GONE (deleted, not emptied to `[]`). → fixture of `TestApply_Modelless_DirectPinsNothing` (Task 2).
3. `ccx use <modelless> <explicit-id>` — hard "not found" error, nothing written anywhere. → `TestApply_Modelless_ExplicitModelArgStillErrors` (Task 2).
4. Modelless anthropic provider without `auth_token` — env carries NO `ANTHROPIC_AUTH_TOKEN` and the previous provider's token is wiped (Claude Code must authenticate with its own account, its own header). → part of `TestApply_Modelless_DirectPinsNothing` (Task 2).
5. `ccx test` on a modelless provider — passes the structural check (URL + credential present) with zero probes; no "no models listed" failure; summary renders 0 models. → `TestTest_ModellessProviderStructuralOnly` (Task 4).

---

### Task 1: models — `Settings.ClearModelPins`

**Files:**
- Modify: `internal/models/settings.go` (add next to `SetModelPin`, ~line 125)
- Test: `internal/models/settings_test.go`

**Interfaces:**
- Consumes: `jsonpatch.Delete` (already imported in settings.go; deleting an absent key is a safe no-op — production `SetModelPin` deletes `enforceAvailableModels` unconditionally today).
- Produces: `func (s *Settings) ClearModelPins() error` — deletes the top-level `model`, `availableModels`, and `enforceAvailableModels` keys; everything else untouched; error-wrapped like the neighbors (`settings: dropping <key>: %w`).

- [ ] **Step 1: Write the failing tests in `internal/models/settings_test.go`**

```go
// ClearModelPins — the modelless-provider mode: the pin pair is DELETED
// (ccx-owned wholesale — leftovers from the previous provider die), not
// emptied; the stale enforce lock dies with them.
func TestSettings_ClearModelPinsDeletesKeys(t *testing.T) {
	in := "{\n  \"model\": \"old\",\n  \"availableModels\": [\"old\"],\n  \"enforceAvailableModels\": true,\n  \"env\": {\"A\": \"1\"}\n}\n"

	s, err := models.LoadSettings(writeSettings(t, in))
	require.NoError(t, err)
	require.NoError(t, s.ClearModelPins())

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(s.Bytes(), &top))
	require.NotContains(t, top, "model")
	require.NotContains(t, top, "availableModels")
	require.NotContains(t, top, "enforceAvailableModels")
	require.JSONEq(t, `{"A": "1"}`, string(top["env"]))
}

// A file that never carried the keys: the clears are no-ops, nothing appears.
func TestSettings_ClearModelPinsOnFileWithoutKeys(t *testing.T) {
	in := "{\n  \"env\": {\"A\": \"1\"}\n}\n"

	s, err := models.LoadSettings(writeSettings(t, in))
	require.NoError(t, err)
	require.NoError(t, s.ClearModelPins())

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(s.Bytes(), &top))
	require.NotContains(t, top, "model")
	require.NotContains(t, top, "availableModels")
	require.NotContains(t, top, "enforceAvailableModels")
	require.JSONEq(t, `{"A": "1"}`, string(top["env"]))
}
```

(Add `"encoding/json"` to the test file's imports.)

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/models/ -run TestSettings_ClearModelPins -count=1`
Expected: FAIL — `s.ClearModelPins undefined`

- [ ] **Step 3: Implement `ClearModelPins` in `internal/models/settings.go`**

Doc comment: the modelless-provider counterpart of `SetModelPin` — deletes `model`, `availableModels`, `enforceAvailableModels` (the pin pair is ccx-owned wholesale; a leftover would pin foreign models onto the default lineup). Body: three `jsonpatch.Delete(s.raw, nil, key)` calls, each reassigning `s.raw`, errors wrapped `settings: dropping <key>: %w` — mirror the existing `enforceAvailableModels` delete.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/models/ -count=1`
Expected: PASS (new tests + all existing golden tests green)

- [ ] **Step 5: Commit**

```bash
git add internal/models/settings.go internal/models/settings_test.go
git commit -m "ccx: Settings.ClearModelPins — delete the model pin pair for modelless providers"
```

---

### Task 2: switcher — the modelless switch path

**Files:**
- Modify: `internal/services/switcher/pin_model.go:115` (nil guard at top of `pinModel`)
- Modify: `internal/services/switcher/apply_locked.go:30-37` (conditional resolution), `:66-76` (daemon branch)
- Modify: `internal/services/switcher/apply_direct.go:13-54` (`applyDirect` nil handling, `directEnv` doc)
- Modify: `internal/services/switcher/write_settings.go:21-56` (clear branch + doc)
- Modify: `internal/services/switcher/apply.go` (doc comment on `Apply`, add the `modelID` helper)
- Test: `internal/services/switcher/apply_modelless_test.go` (new aspect file, package `switcher_test` — reuses `newTestSwitcher`, `newDirectSwitcher`, `settingsEnv`, `readState`, `readSettings`, `wireDaemon` from the existing test files)

**Interfaces:**
- Consumes: `Settings.ClearModelPins() error` (Task 1), `switcher.PinnedKeysForTest()` (existing export).
- Produces: internal behavior — `Apply(ctx, key, "")` succeeds on a modelless provider with `model = nil`; helpers: `func modelID(model *models.Model) string` in `apply.go` (returns `model.ID`, `""` for nil).

- [ ] **Step 1: Write the failing tests in `internal/services/switcher/apply_modelless_test.go`**

```go
// Modelless-provider tests: a profile without models pins nothing
// model-related — Claude Code runs its own default lineup
// (docs/superpowers/specs/2026-12-03-modelless-providers-design.md).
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
```

Fixture writes a settings file carrying EVERY leftover the switch must clear (precedent: `TestApply_DirectEffortLevel` rewrites the fixture file in-test):

```go
// modellessLeftovers — settings.json seeded with every model-related leftover
// a previous pinned provider may have left: the switch must delete the pin
// pair and modelSettings, wipe the pinned env, keep user keys.
const modellessLeftovers = `{
	"env": {
		"API_TIMEOUT_MS": "3000000",
		"ANTHROPIC_STALE_KEY": "old",
		"ANTHROPIC_MODEL": "glm-old"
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
// user keys kept, state carries an empty model.
func TestApply_Modelless_DirectPinsNothing(t *testing.T) {
	sw, rec, sp := newModellessDirect(t)

	out, err := sw.Apply(context.Background(), "p", "")
	require.NoError(t, err)
	require.Contains(t, out, "direct")
	require.NotContains(t, out, "model")

	env := settingsEnv(t, sp.Config.SettingsPath())
	require.Equal(t, "https://api.anthropic.com", env["ANTHROPIC_BASE_URL"])
	require.NotContains(t, env, "ANTHROPIC_AUTH_TOKEN", "no auth_token — Claude Code's own account authenticates")
	require.NotContains(t, env, "ANTHROPIC_API_KEY")
	for _, key := range switcher.PinnedKeysForTest() {
		require.NotContains(t, env, key, key)
	}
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
```

Note: this file imports `switcher` for `PinnedKeysForTest()` — copy the import block style from `apply_direct_test.go`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/services/switcher/ -run 'TestApply_Modelless|TestApply_NoDefaultFlagged' -count=1`
Expected: FAIL — `TestApply_Modelless_DirectPinsNothing` errors ("has no default model"); the others fail too (no clear branch yet)

- [ ] **Step 3: Implement the switcher changes**

`pin_model.go` — guard at the top of `pinModel`:

```go
func pinModel(env map[string]string, profile *models.Profile, model *models.Model) {
	if model == nil {
		return // a modelless provider pins nothing — Claude Code keeps its defaults
	}
	// … existing body unchanged (a nil model only occurs with an empty
	// model list, so the scans below would be no-ops anyway; the guard
	// exists for the derefs)
```

`apply.go` — doc comment on `Apply`: `modelArg is a name or id (empty = the provider's default model; a modelless provider switches with an empty arg)`. Add the helper:

```go
// modelID — the selected model's id for writeSettings/writeState; "" when
// the provider has no models (modelless: nothing is pinned, state keeps an
// empty model).
func modelID(model *models.Model) string {
	if model == nil {
		return ""
	}

	return model.ID
}
```

`apply_locked.go` — replace the resolution block (lines 30-37):

```go
var model *models.Model
switch {
case modelArg != "":
	m, ok := profile.ResolveModelEntry(modelArg)
	if !ok {
		return "", fmt.Errorf("ccx: model %s not found in provider %s (see ccx list)", modelArg, profileKey)
	}
	model = m
case len(profile.Models) > 0:
	m, ok := profile.ResolveModelEntry("")
	if !ok {
		return "", fmt.Errorf("ccx: provider %s has no default model — specify one: ccx %s <model>", profileKey, profileKey)
	}
	model = m
}
// model == nil: a modelless provider — the switch pins nothing model-related
```

Daemon branch (lines 66-76): compute `mid := modelID(model)` once; pass `mid` to `writeSettings` and `writeState`; message:

```go
out := fmt.Sprintf("Switched: %s · %s", profile.Name, baseURL(port))
if model != nil {
	out = fmt.Sprintf("Switched: %s · model %s · %s", profile.Name, model.ID, baseURL(port))
}

return out, nil
```

`apply_direct.go` — in `applyDirect`: `mid := modelID(model)`; pass `mid` to `writeSettings`/`writeState`; message:

```go
out := fmt.Sprintf("Switched: %s · %s (direct)", profile.Name, profile.BaseURL)
if model != nil {
	out = fmt.Sprintf("Switched: %s · model %s · %s (direct)", profile.Name, model.ID, profile.BaseURL)
}
```

`write_settings.go` — replace the `SetModelPin` call (line 54) and extend the doc comment (`model` is `""` for a modelless provider):

```go
if model == "" {
	if err := settings.ClearModelPins(); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
} else if err := settings.SetModelPin(model, profile.ModelIDs()); err != nil {
	return fmt.Errorf("ccx: %w", err)
}
```

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/services/switcher/ -count=1`
Expected: PASS — the new tests plus every existing test (the with-models paths are byte-identical: `TestApply_HappyPath`, `TestApply_DirectAnthropic`, envref suite, daemon/rollback suites)

- [ ] **Step 5: Commit**

```bash
git add internal/services/switcher/
git commit -m "ccx: modelless providers switch without pinning anything model-related"
```

---

### Task 3: cli — use, menu, list

**Files:**
- Modify: `internal/cli/command_menu.go:41-53` (modelless branch in `runMenu`)
- Modify: `internal/cli/command_list.go:30-38` (hint line)
- Test: `internal/cli/use_test.go` (rework `TestCommandUse_NoDefaultModel`, add the modelless success test)
- Test: `internal/cli/commands_test.go` (add the list-hint test)

**Interfaces:**
- Consumes: Task 2's `Apply(ctx, key, "")` success on modelless providers.
- Produces: user-visible behavior — `ccx use <modelless>`, menu direct switch, list hint.

- [ ] **Step 1: Write the failing tests**

In `use_test.go` — REPLACE `TestCommandUse_NoDefaultModel` (its current fixture — a modelless provider expected to fail — pins the OLD behavior this feature reverses) with two tests:

```go
// A modelless provider switches with no model argument: direct path, empty
// state model (the Anthropic-account case).
func TestCommandUse_ModellessProviderSwitches(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	p := &models.Providers{}
	p.Providers.Set("bare", &models.Profile{
		Name:     "Anthropic account",
		Protocol: models.ProtocolAnthropic,
		BaseURL:  "https://api.anthropic.com",
	})
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	require.NoError(t, os.WriteFile(sp.Config.SettingsPath(), []byte(`{"env": {}}`), 0o600)) //nolint:gosec // test sandbox
	var out bytes.Buffer

	code := cli.Execute([]string{cmdUse, "bare"}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "direct")

	st := readStateFile(t, sp.Config.StatePath())
	require.Equal(t, "bare", st.Provider)
	require.Empty(t, st.Model)
}

// A provider WITH models but none default-flagged still demands an explicit
// id — the exact old contract.
func TestCommandUse_NoDefaultModel(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	p := &models.Providers{}
	p.Providers.Set("bare", &models.Profile{
		Name:     "Bare",
		Protocol: models.ProtocolAnthropic,
		BaseURL:  "https://x",
		Models:   []models.Model{{ID: "m1"}, {ID: "m2"}},
	})
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	var out bytes.Buffer

	code := cli.Execute([]string{cmdUse, "bare"}, &out)

	require.NotEqual(t, 0, code)
	require.Contains(t, out.String(), "no default model")
}
```

(An explicit-unknown-id on a modelless provider is already pinned by Task 2's `TestApply_Modelless_ExplicitModelArgStillErrors` through the same Apply seam — no cli-level duplicate.)

In `commands_test.go` — add next to the other list tests (follow `TestCommandList_OrdersByFile`'s imports/helpers):

```go
// A modelless provider renders the defaults hint instead of model rows.
func TestCommandList_ModellessHint(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	p := &models.Providers{}
	p.Providers.Set("bare", &models.Profile{Name: "No models", Protocol: models.ProtocolAnthropic})
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
	var out bytes.Buffer

	code := cli.Execute([]string{"list"}, &out)

	require.Equal(t, 0, code)
	require.Contains(t, out.String(), "(no models — Claude Code defaults)")
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/cli/ -run 'TestCommandUse_Modelless|TestCommandUse_NoDefaultModel|TestCommandList_ModellessHint' -count=1`
Expected: FAIL — `TestCommandUse_ModellessProviderSwitches` exits 1 with "no default model"; `TestCommandList_ModellessHint` misses the hint

- [ ] **Step 3: Implement**

`command_menu.go` — in `runMenu`, replace lines 41-53 (move the blank-line print above the branch so both paths emit it):

```go
profileKey := providers.Providers.Keys[chosen[0]]
profile := providers.Providers.Get(profileKey)

fmt.Fprint(stdout, "\n")

if len(profile.Models) == 0 {
	// the chain stopped at the provider: a modelless provider — switch
	// directly, Claude Code keeps its default model lineup
	return runUse([]string{"use", profileKey}, stdout)
}
model := profile.Models[chosen[1]].ID

return runUse([]string{"use", profileKey, model}, stdout)
```

(`menuStages` needs NO change — it already ends the chain on an empty model list; `TestMenuStages_ProfileWithoutModelsEndsChain` stays green and now means "switch directly". Update its trailing comment wording only if wording now misleads.)

`command_list.go` — in the provider loop:

```go
if len(prof.Models) == 0 {
	fmt.Fprintln(stdout, "  (no models — Claude Code defaults)")
	continue
}
```

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/cli/ -count=1`
Expected: PASS (all cli tests, including the untouched menu-stage tests)

- [ ] **Step 5: Commit**

```bash
git add internal/cli/
git commit -m "ccx: cli treats modelless providers as first-class — use/menu switch directly, list hints"
```

---

### Task 4: tester — modelless passes structural

**Files:**
- Modify: `internal/services/tester/validate_profile.go` (drop the "no models listed" failure)
- Test: `internal/services/tester/service_test.go`

**Interfaces:**
- Consumes: the existing Run harness (`newProviders().With(...).done()`, `anthropicUpstream`, `sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})`).
- Produces: `validateProfile` accepts an empty model list; the model loop in `testProvider` already runs zero probes over it (no code change needed there).

- [ ] **Step 1: Write the failing test in `service_test.go`**

```go
// A modelless provider passes the structural check and fires zero probes —
// the daemon starts, nothing model-related is exercised (the summary
// therefore shows 0 models for it).
func TestTest_ModellessProviderStructuralOnly(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("anthropic-acct", &models.Profile{
		Name:      "Anthropic account",
		Protocol:  models.ProtocolAnthropic,
		BaseURL:   up.URL,
		AuthToken: "secret",
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.Equal(t, "anthropic-acct", res.Key)
	require.NoError(t, res.Err, "no 'no models listed' failure — modelless is valid")
	require.Empty(t, res.Models)
	require.Equal(t, 1, report.ProvidersOK)
	require.Equal(t, 0, report.TotalModels)
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/services/tester/ -run TestTest_ModellessProviderStructuralOnly -count=1`
Expected: FAIL — `res.Err` = "no models listed"

- [ ] **Step 3: Implement in `validate_profile.go`**

Delete the `len(p.Models) == 0` check (lines 29-31). Update the doc comment: "models listed and sane" → the structural phase validates the LISTED models when any exist; a modelless provider is valid — the daemon runs and no probes fire.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/services/tester/ -count=1`
Expected: PASS (new test + `TestTest_ProviderError_StructuralModels` "no id"/"duplicate id" stay green — per-model checks are untouched)

- [ ] **Step 5: Commit**

```bash
git add internal/services/tester/
git commit -m "ccx: tester accepts modelless providers — structural pass, zero probes"
```

---

### Task 5: docs + full gate

**Files:**
- Modify: `CLAUDE.md` (the Model pinning invariant bullet in Key invariants)

- [ ] **Step 1: Update `CLAUDE.md`**

In the **Model pinning** invariant, append a paragraph (after the effort/modelSettings sentence block, before Role flags): a provider with NO `models` is modelless — ccx pins nothing model-related on switch: settings `model` and `availableModels` are DELETED (ccx-owned wholesale, the owner-approved 2026-12-03 semantics), no `ANTHROPIC_MODEL`/`ANTHROPIC_DEFAULT_MODEL`/role/subagent/adviser pins, `modelSettings` dies empty, `advisorModel` stays untouched; `ccx use <key>` (empty arg) switches it and `state.json` keeps an empty model; the menu switches directly; `ccx test` passes structural with zero probes. The motivating provider is the Anthropic account itself (`protocol: anthropic`, `base_url: https://api.anthropic.com`, no `auth_token` — Claude Code goes direct and authenticates with its own account; no credential-kind knob, owner decision 2026-12-03). Point to the spec: `docs/superpowers/specs/2026-12-03-modelless-providers-design.md`.

- [ ] **Step 2: Full gate**

Run: `make test`
Expected: PASS, coverage ≥ 80%
Run: `make lint`
Expected: clean
Run: `gofumpt -l .`
Expected: no output (if files listed → `make format`, re-run `make test`)

- [ ] **Step 3: Commit**

```bash
git add CLAUDE.md
git commit -m "docs: CLAUDE.md — the modelless-provider invariant (pin nothing, clear the pin pair)"
```
