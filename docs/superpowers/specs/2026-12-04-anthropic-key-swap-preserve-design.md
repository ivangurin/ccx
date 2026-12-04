# Anthropic key swap preserves settings (anthropic → anthropic, both modelless) — design

Date: 2026-12-04
Status: approved (owner, this session)

## Intent

The owner keeps several Anthropic API keys as several `protocol: anthropic`
providers in providers.json. When one key hits its rate limit, the swap to
the next key must be a pure credential exchange: `ANTHROPIC_BASE_URL` +
`ANTHROPIC_AUTH_TOKEN` change, and everything else in settings.json — the
selected model (`model`, `availableModels`), `modelSettings`, the model env
pins (`ANTHROPIC_MODEL`, `ANTHROPIC_DEFAULT_MODEL`, the role family,
subagent, the context trio) — stays exactly as it was.

Today this exact scenario is the most destructive one: both providers
modelless ⇒ the modelless invariant (2026-12-03, `applyModelFacts`) deletes
the pin pair and `modelSettings`, and `staleEnvKeys` wipes every
`ANTHROPIC_*` key absent from the fresh block. That invariant was written
against FOREIGN pins (glm ids landing on the default lineup) and stays right
for translated→modelless — but between two modelless anthropic providers the
"foreign" pins are the user's own live setup, and destroying them breaks the
session's model selection. The credential swap is not a model decision and
must not act like one.

## Goals

- `ccx use <keyB>` from a modelless anthropic provider to a modelless
  anthropic provider touches ONLY the two credential keys.
- The condition is evaluated from facts on disk: state.json's provider,
  resolved in the same providers.json snapshot the switch already loaded.

## Non-goals / anti-goals

- Translated → anthropic-modelless keeps today's destructive full apply:
  foreign pins must die — that IS the modelless invariant working as
  intended.
- anthropic WITH models → anthropic modelless stays destructive (the owner
  scoped preserve to both-modelless explicitly).
- No daemon-path changes: an anthropic profile never reaches it.
- No schema changes, no new provider fields, no new flags.

## Approaches

1. **Preserve branch on the direct path, condition = both sides
   anthropic-modelless (the owner's condition)** — PICKED. The condition is
   cheap to evaluate (state.json + the already-loaded providers snapshot) and
   lands exactly on the owner's scenario; every other transition keeps the
   current semantics, so nothing else can regress.
2. **Any switch INTO an anthropic-modelless provider preserves** — rejected:
   coming from a translated provider it would keep glm ids on the Anthropic
   account's /model lineup — the exact leak the 2026-12-03 invariant
   prevents.
3. **Preserve whenever both sides are protocol anthropic (models
   irrelevant)** — rejected: anthropic-with-models → modelless would carry
   the old roster's `availableModels`/`modelSettings` over — stale ids pinned
   onto the default lineup, the same leak shape; the owner explicitly scoped
   preserve to both-modelless.

## The decided behavior

- **Condition**: the new profile satisfies
  `protocol == anthropic && len(Models) == 0`, AND the current provider —
  state.json's `provider` key looked up in the providers.json snapshot —
  resolves and satisfies the same predicate. Missing/corrupt state.json, an
  unknown key, or a predicate failure ⇒ full apply exactly as today.
- **Preserve write**: the env patch sets/replaces `ANTHROPIC_BASE_URL` and
  `ANTHROPIC_AUTH_TOKEN` and nothing else — no stale sweep, no provider flag
  vars, no always-env (strictly "меняем только два ключа"); the model facts
  step (`ClearModelPins` / `SetModelSettings` / advisorModel) is skipped;
  everything outside env — `enforceAvailableModels`, user blocks, key order —
  stays untouched.
- **One correctness exception**: the new provider carries no `auth_token`
  (the "own Anthropic account" case) ⇒ the previous `ANTHROPIC_AUTH_TOKEN`
  is still REMOVED — keeping it would keep serving the rate-limited key.
- The one-time backup, the trailing PrettyPrint normalization and the
  WriteAtomicRaw perm policy apply on the preserve path exactly as on the
  full path.
- state.json is written as today (new provider key, empty model, updated);
  the success line is unchanged ("Switched: <name> · <url> (direct)").
- Re-switch to the SAME key while state already names it: also preserve (a
  pure two-key rewrite; the sweep skipping here is accepted — a same-key
  re-switch is the owner saying "nothing but the credential should move").

## Left to the builder

- The seam: precompute the preserve flag in `applyLocked` (it holds the
  providers snapshot) or resolve it inside `applyDirect` — builder's call;
  keep the one-operation-per-file convention.
- A state.json reader may need surfacing (restore reads the file — reuse
  whatever exists before writing a new one).
- Tests: preserve happy path (new provider with and without `auth_token`);
  translated current → destructive; corrupt/absent state.json → destructive;
  state names an anthropic provider that has since gained models →
  destructive; same-key re-switch → preserve; the pretty-print fixpoint holds
  on the preserve path. The existing modelless tests seed no state.json, so
  they keep passing under the new condition — their meaning shifts to "no
  current provider ⇒ full apply"; say so in their comments.
