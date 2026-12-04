# Provider menu shows the name only — design (small change)

Date: 2026-12-04. Status: approved.

## Intent and why

In the `ccx` interactive menu the provider rows currently render as
`<key> - <name>` (id in Label, `Profile.Name` in Detail). The owner wants
provider rows to follow the model rows' precedent: the display name only,
no id on the row; when `Name` is empty the key is the fallback (a provider
must never render an empty row).

## Goals / non-goals

- Goal: provider rows in the `ccx` menu show `Profile.Name` only
  (fallback: key), TUI and the numbered fallback alike.
- Non-goal: `ccx list` and `ccx status` stay untouched — they remain the
  key reference for `ccx use <key>`.
- Non-goal: no schema change — `name` already exists on Profile; a `label`
  field is NOT added (providers are keyed, unlike models).

## Approaches

- **Chosen: name in Label, empty Detail, key fallback** — mirrors
  `modelMenuItems` exactly; one function changes.
- Rejected: keep the key in `Detail` — contradicts the requirement
  ("без ид": the id must not ride the row at all).
- Rejected: add a provider `label` field to the schema — redundant; the
  display-name slot already exists as `name`.

## Decided behavior

- `profileMenuItems` (internal/cli/command_menu.go): `Label = Name`,
  `Detail = ""`; empty `Name` → `Label = key`.
- The key stays discoverable: the model stage header shows it
  ("Choose a model · <key>").
- The menu filter now matches names (Filter matches Label+Detail; Detail
  is empty) — same semantics as the model filter ("the filter matches
  labels"). A named provider is no longer findable by key in the filter.
- The numbered fallback (`FallbackSelect`) renders the same Items —
  follows automatically.
- Tests: pin the new row shape in `command_menu_test.go` (name in Label,
  Detail empty, key fallback).

## Left to the builder

- Exact test placement/fixture tweaks (the existing fixture already has
  named and unnamed-style providers to extend).
