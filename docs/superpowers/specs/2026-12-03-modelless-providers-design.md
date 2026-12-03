# Modelless providers — design

Date: 2026-12-03
Status: approved (owner, this session)

## Intent

A provider in providers.json may omit `models` entirely: ccx then pins
nothing model-related and Claude Code runs with its own default model
lineup. The motivating case is a provider pointing at the Anthropic
account itself (`protocol: anthropic`, `base_url: https://api.anthropic.com`,
no `auth_token`, no `models`): Claude Code goes direct, supplies its own
auth header from its logged-in account, and the built-in default model
roster needs no manual upkeep as Anthropic's catalog changes.

## Goals

- Switching a provider with no `models` works end to end: `ccx use <key>`,
  the interactive menu, `ccx status`, `ccx test`.
- No model-related state leaks between providers: what the previous
  provider pinned (settings `model`, `availableModels`, `modelSettings`,
  ANTHROPIC_* model env) dies on switching to a modelless one.
- The schema stays unchanged: absence of `models` IS the mode — no new
  fields, no migrations.

## Non-goals / anti-goals

- No new credential variants (ANTHROPIC_API_KEY / x-api-key): a direct
  anthropic provider without `auth_token` already writes no credential
  var, and the stale sweep wipes the previous provider's
  ANTHROPIC_AUTH_TOKEN — Claude Code authenticates with its own account
  (owner decision, 2026-12-03: "антропик ходит напрямую и сам
  подставляет заголовок").
- No `use_defaults`-style boolean: an absent list is the honest signal.
- Not anthropic-only: the "pin nothing" semantics is protocol-independent;
  translated providers simply run daemonized without model pins.

## The decided behavior

- Switcher (`applyLocked`): model resolution becomes conditional — a
  non-empty model arg resolves as today (unknown id → the same "not
  found" error); an empty arg on a provider WITH models resolves the
  default as today (no default flagged → the same error); an empty arg
  on a modelless provider proceeds with model = nil. state.json gets an
  empty `model`; the success message drops the model segment.
- Direct anthropic path: unchanged except pinning — base_url into
  settings.json, ANTHROPIC_AUTH_TOKEN only when auth_token is set
  (existing behavior), no model env pins.
- Daemon path (translated): unchanged restart choreography, env without
  model pins.
- settings.json: `model` and `availableModels` are DELETED (ccx-owned
  wholesale — leftovers from the previous provider must die). The env
  side already handles itself: unwritten ANTHROPIC_*/managed keys are
  wiped by staleEnvKeys; `modelSettings` with an empty map is deleted by
  SetModelSettings; `advisorModel` is not ccx-owned and stays untouched.
  The one new settings.go capability: SetModelPin's "no pin" mode.
- Menu: a modelless provider ends the staged chain at the provider level
  and switches immediately (replacing today's "has no models — ccx edit"
  error).
- ccx test: structural validation drops the "no models listed" failure;
  a modelless provider passes structural and runs zero model probes
  (rendered as 0/0 models).
- ccx list: a modelless provider renders a hint line "(no models —
  Claude Code defaults)" (cosmetic, owner-approved).

## Approaches considered

1. Anthropic-protocol-only gate — rejected: the semantics is identical
   for every protocol; a protocol branch buys nothing and splits the
   mental model.
2. Explicit schema flag (e.g. `default_models: true`) — rejected: absence
   of the list is already an unambiguous signal; a flag duplicates it and
   grows the schema.
3. Chosen: absence of `models` = pin nothing, for all protocols.

## Left to the builder

- Exact shape of the conditional resolution in applyLocked (keep both
  existing error texts for providers WITH models byte-identical — tests
  pin them).
- SetModelPin signature/shape for the no-pin mode (delete both keys;
  jsonpatch Delete on an absent key is already a safe no-op — see the
  unconditional enforceAvailableModels delete).
- Test coverage for: direct switch of a modelless provider (env carries
  no ANTHROPIC_* model keys, settings lose model/availableModels), daemon
  path, menu chain ending early, tester structural-only pass, the
  unknown-model-arg error preserved, and with-models providers behaving
  byte-identically to today.
