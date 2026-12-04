# Provider Menu Rows Show the Name Only — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** In the `ccx` provider menu a row shows `Profile.Name` only (key as the fallback when the name is empty) — the id never rides the row, mirroring the model rows' precedent.

**Architecture:** One builder function changes (`profileMenuItems` in `internal/cli/command_menu.go`); the TUI and the numbered fallback render the same `[]tui.Item`, so both follow automatically.

**Tech Stack:** Go 1.27, testify (`require`), the project's `tui.Item` shape.

**Spec:** `docs/superpowers/specs/2026-12-04-provider-menu-name-only-design.md`

## Global Constraints

- `ccx list` and `ccx status` stay untouched (the key reference for `ccx use <key>`).
- No schema change — no `label` field on Profile; the display-name slot is `name`.
- Fallback semantics mirror the models exactly: empty string only (`label == ""`), no trimming — a whitespace-only name is rendered verbatim.
- `Detail` stays empty on provider rows (the filter then matches names, same as models).
- Tests live in the external `cli_test` package and drive the menu through `cli.MenuStagesForTest` (the export seam).

## Review Focus

- Empty `Name` → key fallback (a provider must never render an empty row) — pinned in Task 1's test.
- Whitespace-only `Name` → rendered verbatim, no fallback, no trim (models' empty-string semantics) — pinned in Task 1's test.
- Duplicate names across providers → both rows render, no dedup/suffixing (selection is index-based) — pinned in Task 1's test.
- `Detail` empty → the filter can no longer find a named provider by key (accepted design consequence) — pinned implicitly by the `Detail` assertions in Task 1's test.
- The key stays discoverable after selection: the model stage header "Choose a model · <key>" — already pinned by the existing `TestMenuStages_EndsAfterModelLevel` (command_menu_test.go:39), no new test.

---

### Task 1: `profileMenuItems` renders name-only rows

**Files:**
- Modify: `internal/cli/command_menu.go:91-99` (`profileMenuItems`)
- Test: `internal/cli/command_menu_test.go` (new test, local fixture — the shared `menuTestProviders` fixture is left untouched so the existing index-based assertions keep their meaning)

**Interfaces:**
- Consumes: `cli.MenuStagesForTest(providers *models.Providers, defProfile int) tui.NextStage` (export_test.go seam, existing), `tui.Item{Label, Detail}`.
- Produces: `profileMenuItems(providers *models.Providers) []tui.Item` — same signature as today; rows are `Item{Label: name-or-key}` with empty `Detail`.

- [ ] **Step 1: Write the failing test**

Add to `internal/cli/command_menu_test.go`:

```go
func TestMenuStages_ProviderRowsShowNameOnly(t *testing.T) {
	p := &models.Providers{}
	p.Providers.Set("withmodels", &models.Profile{Name: "Has models", Protocol: models.ProtocolAnthropic})
	p.Providers.Set("bare", &models.Profile{Protocol: models.ProtocolAnthropic})
	p.Providers.Set("spaces", &models.Profile{Name: "  ", Protocol: models.ProtocolAnthropic})
	p.Providers.Set("dup", &models.Profile{Name: "Has models", Protocol: models.ProtocolAnthropic})

	next := cli.MenuStagesForTest(p, 0)
	stage, ok := next(nil)
	require.True(t, ok)

	items := stage.Items
	require.Len(t, items, 4)
	require.Equal(t, "Has models", items[0].Label, "the name rides the row")
	require.Empty(t, items[0].Detail)
	require.Equal(t, "bare", items[1].Label, "empty name → key fallback")
	require.Empty(t, items[1].Detail)
	require.Equal(t, "  ", items[2].Label, "whitespace name is verbatim — no trim, no fallback")
	require.Equal(t, "Has models", items[3].Label, "duplicate names both render — no dedup")
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/cli/ -run TestMenuStages_ProviderRowsShowNameOnly -count=1`
Expected: FAIL — `items[0].Label` is `"withmodels"` (the key) and `items[0].Detail` is `"Has models"`.

- [ ] **Step 3: Implement name-only rows in `profileMenuItems` (`internal/cli/command_menu.go:91-99`)**

Replace the loop body: `label := providers.Providers.Get(key).Name`; `if label == "" { label = key }`; append `tui.Item{Label: label}` (no Detail). Update the doc comment to mirror `modelMenuItems`'s wording ("the label only (the id is the fallback when no label is set) — the id never rides the row, the filter matches names").

- [ ] **Step 4: Run the package tests, then the full suite**

Run: `go test ./internal/cli/ -count=1`
Expected: PASS (including the existing `TestMenuStages_EndsAfterModelLevel`, which pins the model stage header "Choose a model · withmodels" — the key stays visible there).

Run: `make test`
Expected: PASS, coverage ≥ 80%.

- [ ] **Step 5: Commit**

```bash
git add internal/cli/command_menu.go internal/cli/command_menu_test.go docs/superpowers/specs/2026-12-04-provider-menu-name-only-design.md docs/superpowers/plans/2026-12-04-provider-menu-name-only.md
git commit -m "feat: provider menu rows show the name only — key as the fallback"
```
