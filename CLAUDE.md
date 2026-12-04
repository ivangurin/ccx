# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Module: `github.com/ivangurin/ccx`, Go 1.27.

ccx (the name is inherited from the bash original) is a single binary for
switching Claude Code LLM providers: the CLI switches profiles, the embedded
daemon (`ccx serve --provider <key> [--port N]`, 127.0.0.1:4567 by default)
owns `ANTHROPIC_BASE_URL` and translates the Anthropic Messages API into the
launched provider's protocol (anthropic-passthrough / openai / copilot /
codex); for openai the upstream credential is pass-through (the token Claude
Code sends travels upstream — the daemon holds no secret of its own). A
rewrite of the bash tool `~/projects/ccx` (the behavior reference; its 78
tests are being ported).

## Commands

```bash
make run           # run daemon in foreground (dev)
make build         # build binary to ./bin/ccx
make install       # build + install to $(PREFIX)/bin/ccx (default /usr/local, sudo)
make uninstall     # remove the installed binary (sudo)
make test          # run all tests with coverage
make lint          # golangci-lint --fix on changed files (new-from-rev=main)
make lint-full     # golangci-lint on all files
make hooks         # activate git pre-commit hook (core.hooksPath → .githooks)
make generate      # gen-mocks + go fix + gofumpt (run after interface changes)
make gen-mocks     # regenerate mockery mocks under */mocks/
make format        # gofumpt -l -w -extra .
make deadcode      # find dead code
```

Run a single test:

```bash
go test ./internal/services/switcher/... -run TestName -count=1
```

Releasing = push an annotated tag `v*` to origin: `.github/workflows/release.yml`
triggers on the tag, bakes `GITHUB_REF_NAME` into `cli.Version` via ldflags
(no version bump commit — the code itself only carries `dev`), attaches
`ccx-mac-<arch>-<tag>.zip` for BOTH darwin/arm64 and darwin/amd64 (the zip
carries the binary AS `ccx` at its root — a per-arch build name at the zip
root breaks the formula's `bin "ccx"` and install.sh; verified live,
v0.4.0 first run), and regenerates `Formula/ccx.rb` in
`ivangurin/homebrew-tap` (pushed via the `TAP_DEPLOY_KEY` deploy key
secret — a write-scoped key, not a PAT, because `GITHUB_TOKEN` cannot push
outside its own repo and PATs cannot be minted via API);
`brew install ivangurin/tap/ccx` tracks the latest release; the formula's
`version` strips the tag's leading `v` (brew convention — upgrade lines read
0.8.0 -> 0.9.0 like everywhere else; URLs/assets re-attach it via
`v#{version}`, and Homebrew's Version cmp rates 0.9.0 > v0.8.0, so the
one-time prefix transition upgrades cleanly; verified live 2026-11-14:
the v0.9.0 workflow succeeded and the tap formula carries `version "0.9.0"`
with `v#{version}` URLs — asset names keep the `v`); install.sh maps
`uname -m` (arm64/x86_64) onto the asset arch; tag messages are release-note
style. Re-releasing the same tag: delete the release AND the remote tag,
re-tag, push — but note GitHub's CDN caches release assets by URL: the
re-created release can serve STALE zip bytes for a while (verified live
2026-11-09 — `?nocache=<timestamp>` on the download URL bypasses it; the
API's `updated_at` tells fresh from stale), and `gh release delete` does
NOT remove the remote tag — a force-pushed re-tag does not refresh it
either; push the tag ref explicitly (`git push origin refs/tags/<tag>`)
or `gh release create` fails with "tag exists locally but has not been
pushed" (verified live, v0.4.0). The tap formula's install step is
`bin.install "ccx"` — `bin` is the destination PATHNAME (prefix/bin), not
an install method; `bin "ccx"` dies inside the build child with an
opaque `ArgumentError: wrong number of arguments` (backtrace pinned to
Formula#bin), the only reliable diagnosis is `brew install --formula` on
a local probe tap or reading formula.rb:1155. The GitHub release BODY is
part of the release (2026-11-28 — all 18 releases backfilled): the
auto-generated "Full Changelog"-only stub is not acceptable — write real
notes in the Added / Changed / Fixed (+ Removed when it fits) sections,
English (the repo's artifact language), every bullet a complete fact with
its consequence, no internal jargon. Sources: the annotated tag message
(it IS the release-note draft) plus the tag range's commit log
(`git log --oneline <prev-tag>..<tag>`) — a thin tag message gets enriched
from the commits, not left thin. Keep the `**Full Changelog**` compare
link at the bottom of the body. Publishing: `gh release edit <tag>
--title <tag> --notes-file <file>` — the body file goes to a temp dir,
and after the edit verify the assets are still attached (edit touches
only title/body, but verify anyway — releases are outward-facing).
The workflow's create step is gotcha-heavy (all verified live, v0.17.0,
2026-12-04): multi-line `gh release create` args need `\` continuations —
a YAML run block splits on newlines, so without them gh creates the release
ASSET-LESS and every zip name executes as a command (exit 127); the pushed
tag itself is fine, but actions/checkout materializes the TRIGGER tag as a
LIGHTWEIGHT local ref pointing at the commit — `git tag -l
--format='%(contents)'` then yields the COMMIT message, so the step
re-fetches the ref (`git fetch --force origin
+refs/tags/<tag>:refs/tags/<tag>`) to rematerialize the annotated tag
object (v0.17.0 shipped a commit-message body and was hand-edited); the
compare link's `git describe` needs `fetch-depth: 0` on checkout (shallow:
"No names found", and the failure is silent — command substitution under
`bash -e` does not abort the step). A fresh-clone probe
(`git clone` + `cat-file -t` + `%(contents)`) is the way to tell the
remote's tag state from the runner's unwrapping. Because the workflow's
printf appends the `**Full Changelog**` line, release-tag messages must NOT
carry a compare link themselves (v0.17.0's message does; from v0.18.0 on,
leave it out) — nor the version header line (the release title carries it)
nor CI/test-internal facts; the section headers take a colon (`Added:` /
`Changed:` / `Fixed:` — the v0.16.0 house style; v0.17.0 shipped bare
headers and a version line and was hand-edited to match). `gh release edit`
has no `--quiet` flag.

## Architecture

CLI (profile switching, editing `~/.claude/settings.json`) + daemon (routing
the Anthropic API to the launched provider's translator; switching = daemon
restart with new launch params). Data ownership: ccx owns its data root
`~/.ccx` (`CCX_HOME`) — providers.json, state.json, logs/,
daemon.lock/pid, switch.lock (the switcher's flock; was the hidden
bash-ccx `.ccx.lock`, renamed the same day as state.json), the
per-provider credential stores auth/<key>.json; of
Claude Code's `~/.claude` only
`settings.json` is touched (edited in place, never moved; `CCX_SETTINGS`
redirects it) plus its one-time backup: the first switch freezes the
original to a fixed `settings.json.bak` next to the file (0600,
`O_EXCL` — later switches never overwrite it; `ccx restore` copies it
back and stops the daemon; known limit for installs that lived through
the old accumulating scheme ≤ v0.7.0: their first post-upgrade switch
freezes an ALREADY ccx-managed file — the pristine pre-ccx original
sits as the oldest file in ~/.ccx/backups and nothing imports it;
restore resets `state.json` to an empty provider — rollback/status read
it, and a stale record after a restore would make the "you stay on the
previous provider" promise a lie). The pre-rename one-time data move from `~/.claude` is gone
(2026-11-07): fresh installs start from `ccx init`; old-world data, if any,
must be copied by hand. providers.json is unversioned, flat — the map sits
under the `providers`
key, connection fields `base_url`/`auth_token`/… sit directly in the provider
entry (2026-11-14: auth_token is the ONLY credential field — api_key,
extra_headers, env, max_tokens_field, reasoning_to_thinking are removed from
the schema; a legacy field in providers.json is ignored on load and dropped
on the next save; the openai translator ALWAYS sends `max_tokens` — the
max_completion_tokens rename died with `max_tokens_field`, newer
api.openai.com models that reject `max_tokens` are unsupported now, owner
decision), `protocol` decides which of them are meaningful; the client
masquerade — UA, editor versions, integration id, originator, prefill — is
code constants, not config; the `daemon` block (`port`, `debug`) is
optional and SWITCHER-OWNED — the switcher reads it and spawns the daemon
with `--port`/`--debug`, the daemon itself never reads the block; a legacy `profiles`
key / `version` / `daemon.auth_token` load forever and self-migrate on the
next load — best-effort rewrite via SaveProviders).

### Layer structure

```
cmd/ccx/main.go                        entry point: main() → cli.Execute
internal/
  cli/                                  cobra command tree (use/list/status/init/serve/...);
                                         Execute(args, stdout) int is the stable seam — bodies
                                         runXxx(argv, stdout) int keep bash-ccx exit codes and
                                         hint texts, cobra owns parsing/help/completion
  app/                                  app.New(cfg, log, usageLog) builds its own provider.New(cfg, log) —
                                         callers never pass a ready provider; serve mode:
                                         lock→route(GetRouteService)→http — the App holds no cfg/log of
                                         its own, everything comes from the service provider (2026-11-14);
                                         e2e_test.go (package app_test): the e2e daemon test over the
                                         suite sandbox (test/e2e is gone)
  config/                               env config + CCX_* paths + providers.json (load/save, 0600)
                                         Home=~/.ccx; settings.json default stays in ~/.claude;
                                         2026-11-28: --providers-file/--settings-file are real cobra
                                         persistent flags on root (help/completion free; migrated off
                                         the Execute argv pre-scan the same day) — root's
                                         PersistentPreRun applies a set flag via os.Setenv (flag > env >
                                         default), so every command keeps reading the one
                                         config.NewFromEnv and the daemon child inherits the override
                                         through its os.Environ(); no flag for state.json — CCX_HOME
                                         moves the whole data root instead. test is cobra-native too
                                         now (--provider/-p via newTestCmd, DisableFlagParsing gone;
                                         positional junk keeps the pinned "usage: ccx test" message in
                                         RunE) — no command parses flags by hand anymore
                                         providers.go: ResolveDaemonPort (flag > CCX_PORT >
                                         daemon.port > 4567)
                                         init.go: ccx init — import from settings/env.json + templates
  models/                               DTOs: anthropic(+sse), openai, codex, profile, providers,
                                         settings, state, admin
  api/
    handlers/                           chi router: /v1/* (messages, count_tokens, models),
                                         /admin/* (health, stop), /health — localhost-only, no token;
                                         guard.go: loopback-Host check (DNS rebinding) + X-Ccx
                                         marker on /admin/* (browser drive-by); openai is pass-through
  services/
    router/                             build-once at startup: --provider key → profile →
                                         translator → Ready() before listening (no in-daemon
                                         switching: a switch is a daemon restart)
    switcher/                           port of bash-ccx apply_profile: flock, one-time original backup
                                         (settings.json.bak, 0600, create-once) + restore, atomic,
                                         managed keys, model pinning, daemon Restart (stop with
                                         SIGTERM/SIGKILL escalation → spawn --provider/--port →
                                         health wait); anthropic → direct env (upstream base_url +
                                         credential, daemon stop)
    tester/                             the ccx test engine: Service over one config (NewService,
                                         Run(ctx, Options)), per-provider probe — structural check →
                                         throwaway daemon on a free port (router.NewService + the full
                                         HTTP layer) → one short probe per model; three-level report
                                         provider → models → per-model errors, settings.json untouched
  provider/                             the service provider (the reference service_provider shape): lazy singletons over
                                         one config — GetDaemon (HTTPDaemon), GetSwitcherService (over the
                                         daemon), GetRouteService (the daemon's single route, router.Build
                                         + Ready inside, single slot pinned by the --provider key —
                                         a second key errors: one provider per daemon process),
                                         GetTesterService (ccx test — per-call run params stay in Options),
                                         GetConfig/GetLogger; NewEnv() for the CLI, New(cfg, log) for
                                         the daemon runtime; consumers are ccx use/restore/test/stop
                                         AND app.Run (2026-11-14 — the daemon launch primitives live
                                         in pkg/spawn so app→provider→switcher→spawn stays acyclic)
  translators/
    translator.go                       Translator + ResponseSink interfaces
    prefill/                            prefill fix (port of copilot-bridge.py)
    anthropic/                          passthrough (auth substitution, SSE not parsed)
    openai/                             Anthropic ⇄ chat/completions (request/response/stream)
    copilot/                            reuse of openai + prefill + VSCode masquerading
    codex/                              Anthropic ⇄ Responses API
  clients/
    openai/                             chat/completions, configurable UA
    copilot/                            GitHub device flow + copilot-token + store
    codex/                              per-provider auth store (flock,
                                         generations) + refresh + OAuth login
  pkg/
    closer/                             LIFO resource shutdown
    logger/                             slog wrapper (dev/json)
    httpserver/                         http.Server with graceful shutdown (WriteTimeout=0: SSE)
    flock/                              file locks (LOCK_EX|LOCK_NB)
    jsonfile/                           atomic JSON writes (tmp+rename, permissions)
    spawn/                              daemon launch primitives (SpawnDetached: Setsid, stderr →
                                         daemon-<launch time>.log; HealthCheck/WaitForStartup — the
                                         wait watches the child and fails fast with the reason) — a leaf
                                         package: app→provider→switcher→spawn stays acyclic
    sse/                                upstream SSE reader + AnthropicWriter
    tui/                                interactive menu (arrows/filter/fallback)
    suite/
      provider/                         the TEST composition root, the reference suite_provider
                                         shape (2026-11-14): sandbox (temp CCX_HOME, CCX_SETTINGS
                                         pinned inside — the live ~/.claude unreachable; the
                                         deliberate NewProvider(t) difference from the bare
                                         reference), lazy GetX getters per concern: clients.go
                                         (GetDaemon/GetDaemonMock, GetCodexAuth(Mock),
                                         GetCopilotToken(Mock) — mockery mocks at the leaves,
                                         mock-by-default seams), services.go (GetSwitcherService — the
                                         REAL switcher over the mock daemon; GetRouteService(key) — the
                                         real route per key via router.Build, cached per key and
                                         Cleaner-closed, panics on a build failure — the fixture-bug
                                         contract of the reference suite; unlike the production
                                         single slot, keys cache separately — tests flip providers)
      capture/                          Capture — the mutex-guarded test log buffer (leaf
                                         package: in-graph packages' tests must not import the
                                         suite for it)
```

### Key invariants (from bash-ccx, mandatory)

- **Model schema is id/label-only** (2026-11-14): a model entry is
  `id` + `label` (+ `default`/`max_context_tokens`/`effort`/`subagent`/`adviser`
  and the role flags) — the historical
  `name` alias field is GONE: `ResolveModelEntry` matches by exact id (a bare
  id without the `[1m]` suffix does NOT match the bracketed one), a legacy
  `name` in providers.json is ignored on load and dropped on the next save;
  the model picker (`ccx` menu, TUI and fallback) and `ccx list` render the
  label only (id as fallback), so the filter matches labels.
  Model-level flag pins (2026-11-28, owner decision): `subagent: true` on the
  FIRST model carrying it pins `CLAUDE_CODE_SUBAGENT_MODEL` to that id
  (verbatim, `[1m]` stays — none → the var is wiped, ccx-owned);
  `adviser: true` on ANY model pins
  `CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL=1` (none → wiped, ccx-owned),
  and the FIRST model carrying it pins the settings.json
  `advisorModel` key to the role alias THAT model carries, checked in the
  order fable → opus → sonnet → haiku — an adviser model with no role flag
  and a provider with no adviser model both leave `advisorModel` untouched
  (the key is NOT ccx-owned, unlike modelSettings).
- **Provider menu rows are name-only** (owner decision 2026-12-04, spec
  docs/superpowers/specs/2026-12-04-provider-menu-name-only-design.md):
  `profileMenuItems` renders `Profile.Name` as the row — the key is the
  fallback when the name is EMPTY only (empty-string check, verbatim, no
  trim — mirrors the models' label semantics), the id never rides the row
  (the key stays on the model-stage header "Choose a model · <key>", in
  `ccx list` and `ccx status`), and the menu filter matches names. The
  duplicate-names hazard this exposed is fixed in the tui, not the builder:
  `tui.confirm` resolves the cursor POSITIONALLY through
  `filterIndexes(top.items, top.query)` — the old equality scan over
  `top.items` landed Enter on the FIRST row equal to the chosen one, so two
  providers (or models — pre-existing hazard) sharing a display name made
  the second unreachable. Rows must never be resolved by value.
- **Modelless providers** (owner decision 2026-12-03, spec
  docs/superpowers/specs/2026-12-03-modelless-providers-design.md): a
  provider may carry NO `models` at all — the switch then pins nothing
  model-related. settings `model` + `availableModels` are DELETED
  (`Settings.ClearModelPins`; the pin pair is ccx-owned wholesale — a
  leftover would pin foreign models onto the default lineup, so it dies,
  not empties), `modelSettings` dies with its empty map, `advisorModel`
  stays untouched, and no `ANTHROPIC_MODEL`/`ANTHROPIC_DEFAULT_MODEL`/
  role/subagent/adviser env is written — the stale sweep wipes whatever
  the previous provider pinned. `ccx use <key>` with an empty arg switches
  it (an explicit unknown id still errors "not found"), state.json keeps
  an empty model, the menu ends the chain at the provider level and
  switches directly, `ccx list` prints a "(no models — Claude Code
  defaults)" hint, `ccx test` passes structural with zero probes. A
  provider WITH models but none default-flagged keeps the exact old "has
  no default model" error. Motivating provider: the Anthropic account
  itself (`protocol: anthropic`, `base_url: https://api.anthropic.com`,
  no `auth_token` — Claude Code goes direct and authenticates with its own
  account, its own header; no credential-kind knob, owner decision).
  EXCEPTION — the anthropic key swap (2026-12-04, owner decision, spec
  docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md):
  anthropic → anthropic with BOTH providers modelless — the current one
  verified from state.json against the same providers.json snapshot — is a
  pure key swap (preserve mode): only `ANTHROPIC_BASE_URL`/
  `ANTHROPIC_AUTH_TOKEN` move (a token-less target still drops the old
  token; no stale sweep, no always-env, no model facts — `model`/
  `availableModels`/`modelSettings` and every env pin survive); any
  condition miss (no/corrupt state, unknown, translated or gained-models
  current provider) falls back to the full destructive apply. Same-key
  re-switch preserves too. Motivating case: several Anthropic keys as
  several providers — hitting one key's rate limit must not act like a
  model decision. Found live on the way: `buildEnvBlock` rendered an
  invalid env block for a compact (indent-less) env-less settings.json —
  `IndentOf` returns the opening `{` as the "unit" there (fixed 2026-12-04,
  the appendEntry TrimLeft guard is the precedent).
- **Readiness before settings.json**: switching a translated profile
  (openai/copilot/codex) restarts the daemon with `--provider`/`--port`
  (plus `--debug` when `daemon.debug` is set) and waits for `/health` —
  which answering means the translator's `Ready()` passed (the daemon
  builds the route before listening); on failure, `~/.claude/settings.json`
  is left untouched and the user stays on the previous profile — ENFORCED,
  not just printed: switchAborted respawns the daemon for the provider
  named by state.json (a failed Restart already killed it; a settings-write
  failure after a successful Restart leaves the NEW daemon serving under an
  untouched settings.json). A direct-anthropic previous provider needs no
  rollback; a failed rollback names the recovery command in the error.
  Restart
  kills in-flight SSE requests — accepted trade-off of the restart
  semantics. Port precedence everywhere: `--port` flag > `CCX_PORT` >
  `daemon.port` > 4567 — but the providers.json `daemon` block is read by
  the SWITCHER only (it spawns with explicit `--port`/`--debug`); the
  daemon's own fallback without `--port` is just `CCX_PORT` > 4567.
- **Anthropic passthrough goes direct**: a `protocol: anthropic` profile
  needs no translation — the upstream `base_url` + credential are written
  straight into settings.json (bash-ccx semantics), and the unused daemon is
  stopped best-effort.
- **Codex login is allow-list-gated**: auth.openai.com accepts only the
  registered callback URIs `http://localhost:1455/auth/callback` (fallback
  `:1457`; a busy port gets a `GET /cancel` nudge first) and authorize only
  at `/oauth/authorize` with the codex CLI's exact parameter set
  (`originator=codex_cli_rs`, `codex_cli_simplified_flow`, connectors
  scopes). Any deviation lets the browser login succeed but the issuer never
  redirects — a silent hang until the 15-min budget (verified live). The
  reference is codex-rs `login/server.rs`: read it, don't pattern from
  memory; the flow is verifiable only in a real browser (Cloudflare blocks
  curl on auth.openai.com).
- **Managed keys**: only `ANTHROPIC_*` keys, the
  `max_context_tokens` trio, the legacy `effort` env key (stale sweep only —
  the effort now lives in `modelSettings`, see Model pinning), the
  provider-fact env vars (`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`,
  `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS`, `CLAUDE_CODE_SUBAGENT_MODEL`,
  `CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL` —
  2026-11-28, owner decision: the first two moved OFF the always-env list
  onto provider-level bool fields `disable_nonessential_traffic` /
  `experimental_agent_teams`, the third rides the per-model `subagent`
  flag, the fourth on ANY model carrying `adviser` (even one with no role
  flag — the env gates the feature, advisorModel pins the alias); a true
  field pins the var to "1" overwriting any manual value,
  false/absent wipes it — ccx-owned, not add-only) and the single remaining
  always-env flag are edited (profile env keys are gone — the profile schema
  has no env map anymore); user variables (API_TIMEOUT_MS, MCP tokens)
  are preserved — an always-env key the user set by hand keeps its value
  (add-if-missing, never overwrite).
- **Settings.json edits (2026-11-28, owner decision — supersedes the old
  byte-for-byte formatting invariant)**: only the env block, the model pin,
  modelSettings and advisorModel change; everything else — key order, user
  blocks, values — survives untouched (`internal/pkg/jsonpatch`; a fresh env
  key appends at the end of the block, a replaced one keeps its line; nothing
  is re-marshaled or re-sorted). The WHITESPACE is normalized: every switch
  ends with `Settings.PrettyPrint` — a 2-space indent and a single trailing
  newline via json.Indent (whitespace-only rewrite; TrimSpace + '\n' because
  json.Indent copies the document's trailing whitespace and the patcher
  leaves one behind — the canonical form must be a fixpoint, pinned by the
  golden test's second-switch assertion). The one-time backup still freezes
  the original byte-for-byte — restore is unaffected by the policy change.
- **Model pinning**: the top-level `model` key pins the selected model and
  `ANTHROPIC_DEFAULT_MODEL` pins the provider's default-flagged model — the
  selected one when no model carries `default` (2026-11-16, owner decision;
  a model WITHOUT the flag cannot be selected by an empty model arg — the
  switch requires an explicit id then). The var selects a new session's
  model only when nothing else does (doc precedence: `--model` >
  `ANTHROPIC_MODEL` > settings `model` key > this var) — a ccx-managed
  install always sets the middle two, so its practical effect is the
  /model picker's Default ROW ("Set by ANTHROPIC_DEFAULT_MODEL" label);
  ignored when set to default/inherit/opusplan/haiku or when
  enforceAvailableModels is on — a second reason the lock pair had to go;
  verified via docs fetch: that row resolves the account RUNTIME default —
  the settings `model` key and ANTHROPIC_MODEL do NOT feed it — and the
  ANTHROPIC_DEFAULT_*_MODEL pins redirect it; with DEFAULT_MODEL unset the
  row fell to the built-in
  Opus 5.5 slot → the OPUS pin, which is why "Default (currently glm-5.3)"
  showed while working on glm-5.3-flash; ANTHROPIC_DEFAULT_MODEL is
  v2.1.236+; 2026-11-10: the
  DERIVED legacy multi-mapping `ANTHROPIC_DEFAULT_HAIKU/SONNET/OPUS/FABLE_
  MODEL` / `ANTHROPIC_SMALL_FAST_MODEL` computed from the selection is not
  written — a leftover dies via the `ANTHROPIC_*` stale sweep;
  2026-11-16, owner decision — TWO steps the same day: first the
  `availableModels`/`enforceAvailableModels` pair was dropped entirely,
  then `availableModels` came back as the FULL provider model list
  (`profile.ModelIDs()`, file order): the /model picker must offer every
  provider model while hiding the built-in families none of them map to
  (Fable's row is exactly what the user wanted gone). `enforceAvailableModels`
  stays unwritten and a leftover one is wiped — docs: with enforce on
  Claude Code ignores ANTHROPIC_DEFAULT_MODEL (the Default-row steering
  dies), and with the full list enforce is redundant anyway; a stale
  `availableModels` is replaced in place. Model switching mid-session in
  /model is allowed and belongs to the user, ccx pins only the default). A model entry may carry
  `max_context_tokens` (providers.json): when set, the switch writes
  `CLAUDE_CODE_DISABLE_1M_CONTEXT=1`, `CLAUDE_CODE_MAX_CONTEXT_TOKENS=<v>`,
  `CLAUDE_CODE_AUTO_COMPACT_WINDOW=<v − 10%>`; when unset the trio is wiped —
  the keys are ccx-owned, a manual value dies too. A model entry may also
  carry `effort` → `modelSettings.<bare id>.effortLevel` (2026-11-18,
  owner decision — replaces the env carrier): the switch fills the map for
  EVERY provider model carrying effort (bare id — the `[1m]` suffix is
  stripped; docs: modelSettings is keyed by the canonical bare id and
  matches suffixed session ids onto the same entry), so the level follows
  the model through mid-session /model switches — the single env var pinned
  only the selection. The key is ccx-owned WHOLESALE like availableModels:
  each switch replaces the whole object (a user's /effort save in the same
  file dies on the next switch, exactly like a mid-session model choice
  under the `model` pin); no effortful models → the key is deleted. Values
  are written verbatim (no validation; docs, settings-reference.md fetched
  2026-11-18: effortLevel accepts only low/medium/high/xhigh, `max` is
  session-persistent ONLY via the env var — ccx still writes what the
  config says; requires Claude Code v2.1.251+, honored in user settings).
  The legacy env carrier `CLAUDE_CODE_EFFORT_LEVEL` is no longer written
  but stays in the stale sweep — a leftover from an older ccx dies on the
  first switch (that IS the migration). Role flags (2026-11-16, owner decision — reverses the removal of the
  family, but as explicit config facts instead of derivations): a model entry
  may carry boolean `haiku`/`sonnet`/`opus`/`fable` → the switch scans the
  provider's WHOLE model list and pins the first model carrying a role into
  `ANTHROPIC_DEFAULT_HAIKU_MODEL` / `_SONNET_` / `_OPUS_` / `_FABLE_MODEL`
  (ids verbatim, `[1m]` stays; all four flags may sit on one model; a role no
  model carries writes no var, a manual leftover dies via the stale sweep).
  All four are officially documented Claude Code env vars (haiku also drives
  its background traffic, fable participates in automatic model fallback on
  third-party providers — code.claude.com/docs/en/model-config, 2026-11-14
  snapshot, verified via docs fetch, not from memory). Picker-hiding
  alternatives checked and rejected (docs fetch 2026-11-16): deniedModels
  hides a family by alias but is MANAGED-scope only — ignored with a
  warning in the user settings.json ccx writes; modelPicker +
  replaceBuiltInOptions is user-scope but replaces the whole lineup and
  documented to hide "the rows it adds for availableModels entries" —
  incompatible with the full-list allowlist above. Interaction with the
  Claude Code /model picker (verified against docs 2026-11-16): picker rows
  are ALIAS-based — each ANTHROPIC_DEFAULT_*_MODEL renders a substitute row
  only when its target id is inside availableModels ("alias resolution:
  … cannot redirect an allowed alias to a model outside the list"; excluded
  models are hidden) — so with a role mapped to the SELECTED model the picker
  shows extra rows (Opus/Sonnet) that all resolve to the same upstream id,
  and with a role mapped elsewhere (e.g. haiku → another provider model) those
  rows vanish; a role mapped to a NON-selected model is invisible in the
  picker yet still written to settings.json. With the full-list allowlist,
  switching models mid-session in /model belongs to the user; ccx pins only
  the session default (this sentence supersedes the older "switching belongs
  to ccx, never to /model" claim from before the allowlist returned — do not
  re-tighten). Always-env
  (add-if-missing,
  never overwritten: a user value in settings.json wins):
  `CLAUDE_CODE_AUTO_MODE_SERVER=0` — the only always-env key left
  (2026-11-28, owner decision: the traffic/teams pair moved onto
  provider-level bool fields, see Managed keys).
- **`ANTHROPIC_BASE_URL`**: always the daemon for translated protocols (it
  never changes when switching between them); the upstream URL itself for
  direct anthropic profiles. The credential written alongside is the
  provider's own (`auth_token`, else the placeholder `ccx`): for openai
  it is pass-through — Claude Code sends it, the daemon forwards it upstream
  unchanged.
- **Env references in credential fields** (2026-11-11): `auth_token`
  in providers.json may be a whole-value env reference `$NAME`/`${NAME}` —
  the secret lives in the owner's environment (Claude Code's settings.json
  `env` block does NO interpolation: values are copied as written, so a
  reference there would reach the API as a literal `$NAME`). Expansion
  happens ONLY at the points of consumption — `config.ExpandCredentials`:
  switcher.applyLocked (BEFORE the daemon restart and any write — a missing
  var must not kill the live daemon), tester.testProvider (before the
  structural check — fa8099f semantics, no daemon lift), router.Build
  (before listening) — never on load: LoadProviders' migration rewrite
  (SaveProviders) would persist the expanded secret over the reference.
  Unset or EMPTY variable = hard fail before any side effect; no recursion
  (a var whose value is a reference comes back as that literal text); no
  inline splices (`$NAME-x`, `pre-$NAME` are literal). providers.json keeps
  the reference forever; only settings.json / the Bearer ever see the secret.
- **`state.json`** `~/.ccx/state.json` `{profile, model, updated}` —
  format is 1:1 with bash-ccx's state file (statusline.sh reads it — point
  its path at `~/.ccx/state.json`; the JSON schema is unchanged). Only
  `.provider` reaches statusline.sh from state.json — the model/effort
  segments come from the CC statusline stdin JSON (`.model.display_name` /
  `.effort.level`) and merely MATCH state.json because ccx pins those same
  values (ANTHROPIC_MODEL / modelSettings); verified live 2026-11-18 — the
  owner asked to "switch them to Claude Code data" and they already were.
  Renamed
  from `ccx-state.json` (2026-11-07) with no fallback read: the pre-rename
  file stays on disk unread, same clean break as the legacy data migration.
  statusline.sh also renders `effort.level` (low/medium/high/xhigh/max) from
  the statusline stdin JSON — the whole `effort` object is ABSENT on models
  without effort support, so the segment prints only when present (2026-11-14,
  docs + mock runs; jq fallback `// empty`, no dangling `|`).
- Atomic writes: tmp file in the same directory + rename (one implementation:
  jsonfile.WriteAtomicJSON/WriteAtomicRaw); the backup and ccx-owned configs are
  0600, but an EXISTING target keeps its own perms (settings.json belongs to
  Claude Code — a switch must not silently tighten it).
- **Daemon Stop is home-scoped (foreign-daemon refusal)**: the port is a
  machine-global namespace, CCX_HOME is not — switcher Stop admin-stops only
  a daemon whose pidfile (in the CALLER's home) names a live OWN process
  (`ownsCCX`, ps comm == our binary — NOT a bare signal-0 `pidAlive`, which
  counts any live process including another user's via its EPERM branch); anything
  else answering on the port is a foreign home's daemon and gets an explicit
  error (a direct-profile switch prints a note and stays committed; Restart
  fails fast instead of losing the bind race). ownsCCX in the gate is not
  optional hardening: a SIGKILLed daemon leaves its pidfile behind (the
  defer never runs), so stale pidfiles are ROUTINE, and a reused pid must
  neither be signaled nor admin-stopped. Root cause of the 2026-11-09
  "daemon dies silently, ECONNREFUSED, only model re-selection helps" day:
  `go test`/`make test` runs from parallel Claude Code sessions killed the
  developer's LIVE daemon — the suite sandboxes CCX_HOME/CCX_SETTINGS but not the
  port, fixtures pinned 4567, and the old health-gated Stop trusted
  whatever answered there (verified live: the /admin/* access log named the
  killer — `POST /admin/stop` seconds after `go test ./...`; every death of
  the day matches a test run to the second).
- **Ownership-gate fixtures must name an own-named process**: a test
  pidfile pointing at `/bin/sleep` passes the old pidAlive gate but is
  correctly refused by ownsCCX — the fixture child must re-run the test
  binary itself (`selfChild`/`ownTestChild` + a `GO_WANT_HELPER_PROCESS`
  sleep payload), because ps comm is the identity the gate checks.
- **Daemon exit observability**: SIGHUP is handled like SIGTERM (an
  unhandled SIGHUP kills a Go process with zero output — a whole
  silent-death class), the ctx-cancel exit (the /admin/stop path) logs
  `daemon stopping`, every /admin/* request is logged with its remote addr,
  `--debug` runs a 10s self-dial of own /health (`self-check: listener not
  answering` = alive process, broken listener), and Run starts with a
  `daemon launch` snapshot (pid/ppid/sid/rlimit). `ccx status` probes
  /health and prints `Daemon: up/down/not used (direct)` — it used to show
  nothing about the daemon, which fed a day of "the daemon IS running"
  misdiagnosis (verified live 2026-11-09). Restart's health wait watches the
  spawned CHILD (spawn.WaitForStartup over the Child's death channel from a
  cmd.Wait reaper goroutine): a child that dies mid-wait (route build
  failure, copilot geo-block 403 — verified live 2026-11-16, the child
  exited at 400ms while the switch burned the full 10s budget on a dead
  process) fails the switch IMMEDIATELY with the reason lifted from the
  child's own log ("daemon exited with error" JSONL line), not the generic
  "did not respond within 10s"; the wait status is the fallback when the log
  carries no reason line, and the live-but-never-answering child keeps the
  generic timeout message (verified in tests).

### Translator runtime invariants (v0.0.4 hardening)

- **Upstream read deadlines (readguard)**: first-byte 120s / idle 120s for
  streams, whole-generation 600s for non-stream — a non-stream response's
  first body byte IS the finished generation, so the first-token patience
  must not cap it. A watchdog cancels the request context (client bodies
  expose no net.Conn for SetReadDeadline); timeouts surface as named errors.
- **Copilot quota marking**: under the LEGACY premium-request billing the
  gateway billed one premium interaction per user-initiated turn — tool
  continuations, compaction, subagent and prefill-continuation turns are
  marked `x-initiator: agent` (compact detection matches machine-generated
  signals only; a user typing "Pending Tasks:" still bills). The marking
  stays: legacy annual plans still bill per request. But monthly accounts
  moved to AI credits (2026-06-01, token-metered at API list rates incl.
  cached tokens, 1 credit = $0.01 — no per-request charge, no initiator
  exemption): a 22-request/1.26M-token agent session burned ~118 credits
  with correct marking (verified live 2026-11-07, usage log vs
  credits_used) — under credits the marking cannot reduce cost, only token
  count can. Request/interaction ids derive
  deterministically from session+turn so client retries aggregate into one
  interaction, computed from the PRE-merge body (the tool_result merge
  absorbs the text the turn seed needs). `ccx status` shows the quota panel
  only when the active provider's protocol is copilot, from that provider's
  own credential store.
- **Copilot quota response shape**: `/copilot_internal/user` dropped the
  top-level `premium_interactions` object — the pool now lives in
  `quota_snapshots["premium_interactions"]` with the reset date hoisted to
  top-level `quota_reset_date`; the legacy shape stays parsed as fallback
  (verified live 2026-11-07). The copilot token itself is now an opaque
  `tid=…;…` string, not a JWT, and carries no quota — nothing parses it as
  one (verified live).
- **Billing line strip**: Claude Code leads its system prompt with
  `x-anthropic-billing-header:` — stripped before any upstream (cache-prefix
  noise at best, a rejection on strict gateways at worst); leading line
  only, mid-text occurrences are the user's words.
- **Client session id (sessionid)**: headers first (Session-Id only counts
  beyond 20 chars), then metadata.session_id, then the `_session_` tail of
  metadata.user_id — feeds the codex cache key/session headers and the
  copilot quota ids; empty means no session, never an error.
- **Codex client-version gate**: the backend gates model availability by
  client version — the Version header and the UA carry 0.159.0 and move
  together; a stale one locks newer models out of the catalog.
- **Codex auth generations**: the native codex CLI takes no lock —
  tokens.last_refresh (RFC3339Nano, the token ACQUISITION moment, not the
  write moment) orders generations; a rejected refresh adopts a strictly
  newer on-disk generation (ONE adoptive refresh if its access is also
  expired), saves are compare-and-swap (a newer foreign generation is never
  clobbered); ties and undated files lose — refusing to act on an ambiguous
  order is safer than guessing.
- **Parallel codex function calls carry no argument deltas**: the ChatGPT
  backend streams `response.function_call_arguments.delta` fragments only
  for single calls; parallel calls deliver the complete arguments solely in
  `response.function_call_arguments.done` (top-level `arguments` string)
  and the `output_item.done` item, in either order — the translator seals
  the full string once per item (a delta-streamed item ignores the done
  carriers: input_json_delta concatenates client-side) (verified live
  2026-11-08: parallel Agent launches reached Claude Code with input `{}`
  → InputValidationError on required params; the retried turns then 400'd
  on the poisoned history until the session was abandoned).
- **Codex omitted arguments are a hard 400**: a tool_use without `input`
  must serialize as `arguments:"{}"`, never omitted via omitempty
  (`Missing required parameter: 'input[N].arguments'`, verified live
  2026-11-08 — replaying a history with inputless tool_use calls).
- **Codex `output` is type-strict per item** (verified live 2026-11-08):
  `function_call_output` must carry `output` even when the result is empty
  (`Missing required parameter: 'input[N].output'` — an Agent call that
  returned no content), while every OTHER item type must NOT carry it
  (`Unknown parameter: 'input[N].output'`). A bare string + omitempty
  cannot express both, so `ResponsesItem.Output` is a `*string`: nil keeps
  the field off the wire, `&""` serializes an empty result. The output twin
  of the `arguments:"{}"` rule.
- **A codex stream without a terminal event is a truncation, not an empty
  answer** (verified live 2026-11-08 17:42–17:45): eight consecutive
  requests returned 200 + an EMPTY assistant message — usage log in=0/out=0
  is the tell (no terminal usage arrived; ttft present means the stream
  did start) — and Claude Code rendered "no visible output" and retried
  into the same wall; the identical signature appeared twice on the
  pre-fix binary at 16:50, i.e. a backend-side truncation, not a ccx
  regression. The follow-up window (20:53–20:56, post-fix) exposed the
  actual terminal event: `response.incomplete` with reason
  `max_output_tokens`, NO usage in the payload, ~6–8s after stream start —
  the pre-fix code dropped it as an unknown event, which is what the 17:42
  empties were. The failure is intermittent and backend-side: a byte-exact
  replay of a failing request (reassembled from the CC transcript's
  api-request-blobs) passes minutes later. The stream machine now treats a
  clean end without response.completed/failed/incomplete as an error event
  (usage log 502 "upstream stream ended without completion");
  `response.incomplete` is handled as terminal — usage captured when
  present, `incomplete_details.reason` relayed in the error. Catch the next
  window live with `--debug` to see the raw incomplete event.
- **One unified daemon log** (2026-11-09): everything a daemon emits goes
  into the single `daemon-<launch time>.log` (one per launch, the spawned
  child's stderr redirect — no file sink inside the process) as JSONL lines
  discriminated by the `kind` attribute: plain slog records carry no kind,
  usage is `kind=usage`, request dumps are `kind=reqdump`. The separate
  `usage-YYYY-MM-DD.jsonl` and `dump-<launch time>.log` files are GONE
  (CCX_DUMP_DIR with them); a day's usage slice is
  `jq -c 'select(.kind=="usage")' logs/daemon-*.log` — the recipe reads the
  JSON format; usage lines are info+json PINNED (kind=usage always on a
  JSONL line regardless of CCX_LOG_LEVEL/CCX_LOG_FORMAT), so it works even
  when the diagnostics stream is dev/text or warn-level. JSONL integrity by
  construction: one writer process, slog's handler mutex, one Write per
  line; a dump body rides as an attribute — `json.RawMessage` embeds into
  slog's JSON output VERBATIM (a nested object, not a string — verified
  live), a non-JSON body is handed over as a plain string and escaped by
  the handler, so a broken line is impossible by either path.
  `json.Valid`-gating in reqdump decides which of the two encodings applies.
  The daemon's startup-failure line (msg=`daemon exited with error`, written
  by runServe when app.Run fails) is JSON-PINNED the same way — the
  switcher's reason lift (spawn.startupFailureReason) parses it as JSON, so a
  dev-format text line would degrade every dead-child diagnosis to
  "exit status 1"; with CCX_LOG_FORMAT != json the line is written twice
  (env-format echo for a foreground human + the pinned JSON line, json
  format writes it once).
  A test logger writing into a plain `bytes.Buffer` from a background
  goroutine is a -race FAILURE — wrap it in a mutex (`syncBuffer` /
  `suite_provider.Capture`), `require.Eventually` polls it from the test
  goroutine concurrently. In-process `app.Run` tests must assert on the
  writer passed to Run, NOT on `logs/daemon-*.log` files — the file is
  materialized only by the spawn redirect, an in-process daemon creates no
  file (verified live).
- **Orphan tool_result healing (openai)**: a tool_result whose call is not
  among the pending assistant calls becomes a text block (a dangling
  tool_call_id is a guaranteed 400 on strict upstreams); pairing works by
  subtraction — a mixed tool_result+text message answers some calls without
  ending the turn, system hooks ride through.
- **Anthropic rectify retry**: ONE retry on thinking-contract 400s
  (signature/thinking-block → strip thinking from the history;
  budget_tokens floor → clamp to 1024); unrelated 400s relay untouched; the
  passthrough buffers the body (64 MiB bound; over → 413, never a silent
  truncation) and arms a FRESH deadline for the retry — the retried response
  comes back WITH its guard: the body reads through the guard's context, so
  stopping that guard before the caller relays cancels every streamed retry
  on its first read (unit tests survived on buffered bodies; a gated-chunk
  test pins the stream now). The synthetic 502 body escapes via %q —
  transport errors quote the URL.
- **Usage log**: rides the unified daemon log as `kind=usage` lines
  (provider/protocol/model/stream/tokens/latency/TTFT/status; counts and
  timings only — never bodies or credentials); stream breaks record
  502+error, count_tokens records nothing; passthrough token counts stay
  zero by design (SSE is never parsed there).

### CLI invariants (cobra)

- **Provider shortcut rides on root Args**: an unknown first argument
  reaches the root RunE (which forwards it to `use`) only because root has
  an Args validator set (`cobra.ArbitraryArgs`) — without one cobra answers
  "unknown command" itself (verified live).
- **Cobra built-ins shadow provider keys**: a provider named `completion`
  or `help` cannot be switched via the shortcut — cobra's built-in
  subcommands win (verified live: `ccx completion zsh` prints the script);
  `ccx use completion` still works.
- **Exit codes and hint texts live in the bodies**: RunE wraps the body's
  int into `exitError{code}` (SilenceUsage/Errors on; Execute prints
  cobra-level failures itself as `ccx: <err>` to stdout) — the ported
  bash-ccx tests pin those texts through `cli.Execute`.
- zsh does not word-split an unquoted `$var` — manual multi-word CLI checks
  need explicit arguments or `${=var}` (verified live: a loop over
  "serve --provider x …" tested the shortcut path instead of serve).
- The `[1m]` bracket suffix on a model id (Claude Code's 1M-context
  marker) is a CLIENT-side convention — z.ai accepted `glm-5.3[1m]` on
  2026-11-07..09 morning and began rejecting it mid-day 2026-11-09 with
  `1211 Unknown Model` while `/v1/models` lists only bare ids (verified
  live, both sides); anything probing an upstream must strip the bracket
  suffix for anthropic profiles (`tester.probeID`).
- Go treats `command_test.go` in a non-test package as a TEST file (the
  `_test.go` suffix wins over any convention) — a source file named that
  silently drops out of `go build` and its symbols vanish ("undefined:
  runTest" in cli.go); the fix is a different name (`command_testcmd.go`).
  Same trap shape: a package-level const initialized from an identically
  named const (`probeModelID = probeModelID`) is an initialization cycle
  after a mechanical perl rename — check the const block after scripted
  edits (verified live, 2026-11-09, ccx test work; hit twice more on
  2026-11-14 and once more on 2026-11-28 — perl `s/"lit"/CONST/g` replaces
  the literal INSIDE its own const definition; anchor the substitution away
  from the const block or fix it right after).
- musttag walks NESTED types of a json.Marshal/Unmarshal argument: an
  anonymous struct with all fields tagged still fails the check when a
  nested type's field lacks a tag (`PremiumQuota.Unlimited` — the
  annotation names the Unmarshal call site, not the offending struct;
  verified live 2026-11-14). Adding the tag is wire-visible: a previously
  untagged field under its Go name starts parsing the snake_case key it
  was silently missing.

## Testing

- **The suite sandbox root IS `t.TempDir()`** — a second `t.TempDir()` call
  in the same test returns the SAME directory, so a test that builds its own
  files "next to the sandbox" must nest them in a subdir
  (`filepath.Join(t.TempDir(), "custom")`) or its paths silently collide
  with the sandboxed CCX_HOME/CCX_SETTINGS (verified live 2026-11-28, the
  path-flags tests: a "sandbox settings untouched" assertion kept failing
  because the custom settings path WAS the sandbox one — mkdir the subdir,
  don't trust a second TempDir to differ).

- **Never pin port 4567 in test fixtures** — it is the machine-global port
  of the developer's LIVE daemon; a fixture resolving to it turns the test
  suite into a daemon killer (see the foreign-daemon refusal invariant;
  verified live 2026-11-09). Fixtures take an ephemeral port (`freePort`),
  and tests driving Stop/Restart write a live pid into the sandbox
  daemon.pid — the ownership gate refuses anything else by design.

Tests use testify (`require`). **Every `_test.go` file lives in the external
package `<pkg>_test`, never in-package** (owner rule, 2026-11-14; the tree is
fully cleared — no in-package test file remains, and the in-package-style
`test/e2e` package is gone too): an external test package may import the suite
provider (which imports the whole daemon graph) without cycles. Unexported
symbols that block an out-of-package move get seams in `export_test.go`
(package-scoped, test-build only — `MenuStagesForTest`, `SetQuotaFetcherForTest`,
`SetCopilotAuthClientForTest`, `SetCodexLoginForTest`, `LoginWithBaseForTest`,
`EndpointsForTest`, the copilot/tui re-export blocks); `reqdump.SeqForTest`
remains the production-file variant of the same idea. **MANDATE**: any test
that composes daemon-graph dependencies MUST build them through the suite
provider (`suite_provider.NewProvider(t)`) — hand-composition of
services/daemons in tests is recorded debt, not an option. Upstreams are
httptest fakes; SSE uses golden sequences in testdata. **Test coverage must be
at least 80%** (`make test`, `-coverpkg=./...`).

The superpowers `task-done` script executes its `--` test command as raw argv,
NOT through a shell: pass it word-by-word unquoted (`task-done PLAN N BASE --
go test ./internal/models/ -count=1`); a shell-quoted single argument is
executed as one binary name and dies with "No such file or directory" — the
task is then NOT recorded in the ledger, only the manual test run proves it
(verified live 2026-12-03). The pre-commit hook lints staged Go files
(`golangci-lint`, new-from-rev): revive demands a `default` clause in every
`switch`, goconst flags a string literal's 4th occurrence — a test fixture
would rather change its literal than grow a package-wide const.

**Mocks are mockery** (`.mockery.yaml`, the reference template — `make
gen-mocks`, config appeared 2026-11-14): `switcher/mocks.Daemon`,
`translators/codex/mocks.AuthSource`, `translators/copilot/mocks.TokenSource`
— the client seams; concrete clients (`clients/codex.Client`,
`clients/copilot.Client`) stay unmocked — their consumption boundaries ARE
these interfaces. Suite tests get them via the suite provider
(`sp.GetDaemonMock().EXPECT()...` → `sp.GetSwitcherService()`); the switcher tests'
`wireDaemon` helper arms recording defaults via `RunAndReturn` closures —
`mock.MatchBy` does not compile with this testify version. **Suite boundary**:
the suite composes the daemon graph only — `clients/*` objects and pure leaf
packages keep hand-built tests by design (the codex/copilot translator tests
stay on hand stubs + httptest fakes even out-of-package).

### Manual daemon verification (live, without touching settings.json)

`ccx serve` never writes settings.json — it is safe to run next to a live
Claude Code session (unlike `ccx use`, which switches the provider that
session itself routes through; verify switches in a sandbox CCX_HOME, never
live). One daemon per CCX_HOME (`daemon.lock` flock) — `ccx stop` the
previous one first. `--daemon` detaches (Setsid); a foreground serve under a
harness may be reaped between turns.

The live `~/.ccx` is not a stable fixture: it routes the very session
working on this code, and the owner may switch profiles or hand-move files
mid-task (verified live: state.json was hand-renamed while the rename change
was being built, and a blind hand-copy would have clobbered the fresh file) —
re-check live paths immediately before any write into them.

Diagnostic shape of "copilot stopped answering" (verified live 2026-11-07,
a full evening traced via usage log + daemon-*.log + zsh history + CC
transcripts): `ENOTFOUND` in the client error means the
direct provider's hostname DNS — never the daemon (127.0.0.1 resolves no
name); a bare `Connection error.` right after a switch to a direct
anthropic profile is the switcher's by-design silent daemon stop while the
running session's env still says 127.0.0.1:4567 — a stale-daemon
diagnosis must first check what settings.json pointed at WHEN the failing
session started. daemon-*.log
(one file per launch) records every spawn but NO stop: `/admin/stop`
exits silently (pidfile removed) and SIGTERM logs `signal — shutting
down` — absence of that line means no signal escalation ever ran.

```bash
./bin/ccx serve --daemon --provider <key> --port 4570   # pick a free port
curl -s http://127.0.0.1:4570/health                      # answering == Ready() passed
TOKEN=$(jq -r '.providers.<key>.auth_token' ~/.ccx/providers.json)
curl -s http://127.0.0.1:4570/v1/messages -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"model":"<id>","max_tokens":300,"messages":[{"role":"user","content":"…"}]}'
# same request with "stream":true for SSE; also /v1/models, /v1/messages/count_tokens
```

Credentials per protocol: openai is pass-through (send the profile token);
copilot/codex own theirs (any placeholder bearer works). Prerequisites:
each translated provider needs its own login — `ccx auth <key>`
(copilot: GitHub device flow; codex: ChatGPT OAuth PKCE into
`~/.ccx/auth/<key>.json`) — without it the daemon exits at startup
with `copilot: not authenticated`. Protocol quirks: the codex upstream is
stream-only (non-stream client requests are served by upstream stream +
aggregation) and must send `store:false`; corporate OpenAI-compatible
gateways may block Go's default UA (openai.DefaultUserAgent masquerades it).
`CCX_PORT=<n> ./bin/ccx stop` stops a non-default-port daemon.

## Conventions

- **One file per service method / handler / client call / translator step**
  (the reference convention, applied tree-wide 2026-11-14): one exported
  operation — `switcher/apply.go`, `tester/probe_id.go`,
  `clients/codex/save_cas.go`, `router/serve_messages.go`,
  `handlers/admin_stop.go`. Follow this split when adding operations. The
  package's BASE file keeps the package doc, the type, its constructor and
  the shared consts (`switcher.go`, `client.go`, `translator.go`); private
  helpers ride with their consumer, package-wide ones live in the base file
  or their own shared file (`write_json.go`, `write_read_err.go`). A compact
  type whose API IS the package (`readguard.Guard`, `streamState`,
  `app.Run`'s orchestrator body) is one operation and is not split
  mechanically. Tests mirror: `foo.go` → `foo_test.go`; aspect files are
  fine (reference precedent: `apply_locked_test.go` ← envref, `daemon_test.go`),
  shared test helpers live in the base operation's test file
  (`apply_test.go` holds `fakeDaemon`/`newTestSwitcher`).
- **internal/provider — the service provider** (2026-11-14, the reference
  `service_provider` shape): lazy singletons over one config, getters
  grouped per concern (`clients.go`: `GetDaemon`, `services.go`:
  `GetSwitcherService`, `GetRouteService`, `GetTesterService`), `GetX` naming mirrors the
  reference. Services are constructor-built (`switcher.NewService`,
  `router.NewService`, `tester.NewService` — the reference constructor idiom;
  base files are `service.go`). Consumers: `ccx
  use`/`restore`/`test`/`stop` and `app.Run` — the provider stays the
  composition root: non-serve CLI commands via `provider.NewEnv()`
  (config-only commands stay on `config.NewFromEnv`), the daemon via
  `app.New(cfg, log, usageLog)` which builds its own `provider.New(cfg, log)`
  internally — callers never pass a ready provider (2026-11-14: the App
  holds no cfg/log of its own — `GetConfig`/`GetLogger`/`GetRouteService` come from
  the provider). `GetRouteService(ctx, key)` is the one keyed getter, deliberately
  single-slot: the daemon serves exactly one provider per process
  (switching = daemon restart), a second key errors instead of silently
  replacing; Ready-before-listening lives inside it (`router.NewService`).
  The
  cycle that used to forbid app→provider is gone: the daemon launch
  primitives moved out of `app` into the leaf `internal/pkg/spawn`
  (`SpawnDetached`/`WaitForStartup`/`HealthCheck`; the switcher's spawn seam
  var renamed `spawnFn`), so `app → provider → switcher → spawn` stays
  acyclic — moving runtime-wrong primitives back under `app` reintroduces
  the cycle. The translators and the OAuth client OBJECTS stay outside the
  provider: they are composed inside `router.Build` over the auth stores,
  their consumption seams (`AuthSource`/`TokenSource`) are mocked at the
  suite level.
- **"Why" decision comments** are written in code: they record invariants and
  precedent.
- Tokens/secrets are never logged; request bodies are logged only on error.
- Do not add the `Co-Authored-By: Claude` trailer to commits.
- All project artifacts (code, comments, commit messages, docs) are written
  in English; conversation with the user is in Russian.

## Windows port (2026-12-03, merged from windows-port; live checklist: docs/superpowers/plans/2026-12-03-windows-port.md)

- Per-OS seams live in `//go:build windows` / `!windows` file pairs — flock
  (`LockFileEx`, contention→`ErrLocked`, ALWAYS `LOCKFILE_FAIL_IMMEDIATELY`:
  a blocking LockFileEx is uninterruptible; `LockWait` polls `TryLock`),
  spawn (`DETACHED_PROCESS|CREATE_NEW_PROCESS_GROUP` instead of `Setsid`),
  switcher stop ladder (no console signals for a detached process:
  graceful = the existing POST `/admin/stop` → portWait(10s) →
  `TerminateProcess`; unix keeps SIGTERM/SIGKILL slots), app launch snapshot
  (`x/sys/unix` in the `!windows` file — stdlib `syscall.Getsid` is
  darwin-only; GOOS=linux compiles since this split), browser (`rundll32
  url.dll,FileProtocolHandler` — `cmd /c start` mangles `&` in authorize
  URLs) and editor fallback (notepad). Unix bodies are byte-verbatim moves;
  the only unix-visible deltas: ≤300ms rename retry (harmless), flock
  non-contention error text nesting.
- **ownsCCX on windows** — `filepath.Base(QueryFullProcessImageName)`
  vs `filepath.Base(os.Executable())`, NEVER `os.Args[0]` (bare `ccx`
  from cmd.exe lacks `.exe` while the image path always has it → daemon
  reads as foreign and Stop refuses); a trailing case-insensitive `.old`
  is stripped on the QUERY side so a daemon running from the previous
  update's rename-aside image stays killable (pidfile remains the primary
  gate); aliveness by `WaitForSingleObject(h, 0)` (OpenProcess succeeds
  for a terminated process while handles are open — the zombie case);
  `ERROR_ACCESS_DENIED` = alive (the EPERM branch's twin).
- **`os.Executable()` on windows returns the path cached at process
  creation** (GetModuleFileName) — after the update's rename-aside the
  restarted daemon still spawns from the NEW `ccx.exe` (verified via Win32
  docs + cabal Win32SelfUpgrade precedent, 2026-12-04).
- **`ccx update`** (windows-only command; on darwin it rides the provider
  shortcut and fails like an unknown provider): fetch releases/latest →
  `NeedsUpdate` ("dev" always updates; numeric dot-field compare) →
  pick `ccx-windows-<goarch>-` → download → verify sha256 against
  `SHA256SUMS.txt` — the sums cover the ZIP bytes, verify BEFORE
  extraction → `ExtractExe` (root-exact `ccx.exe`, fail closed naming the
  entries) → 5-minute context timeout → stop daemon → swapImage
  (temp in target dir → stale-`.old` pre-clean → aside → swap → retried
  rollback; both renames ride `jsonfile.RenameWithRetry` — the ONE
  atomic-rename retry, windows AV holds the just-written PE) → restart the
  daemon for the state.json provider (exported surface only; direct-
  anthropic skipped; failure = a note + recovery hint, exit 0). Any
  network/verify/extract failure exits before the daemon stop: no
  half-swap. Known wart: the just-updated `ccx.exe.old` is removed by the
  NEXT update (the running updater holds the image).
- **`console.Prepare()`/`Restore()`** run once in `cli.Execute` (restore on
  every exit): EnableVirtualTerminalProcessing on the OUTPUT handle
  (MakeRaw enables VT INPUT only) + `SetConsoleOutputCP(65001)` /
  `SetConsoleCP(65001)`, saved and restored — the OEM codepage (866/437)
  decodes output in classic conhost AND Windows Terminal's ConPTY alike,
  so all non-ASCII output would mojibake without it; non-console stdout
  bails silently (pipes carry UTF-8 untouched).
- **PATH registry writes in install.ps1/uninstall.ps1** — the .NET
  `GetEnvironmentVariable('…','User')` read EXPANDS REG_EXPAND_SZ and
  `SetEnvironmentVariable` writes REG_SZ: a naive first install destroys
  `%VAR%` references of other tools. Raw read
  (`GetValue(DoNotExpandEnvironmentNames)` + `GetValueKind`), gate/strip
  over raw AND expanded, kind-preserving write (`reg add`-free, via
  RegistryKey), WM_SETTINGCHANGE broadcast. Stop-the-daemon happens right
  before the copy (a failed download must not kill it) with 17×2s retries —
  16 lands the last attempt ON the 30s drain boundary (app.go
  `WithTimeout(30s)`); 17 gives margin. PS 5.1 ANSI: no non-ASCII in .ps1.
- **Release contract**: `ccx-windows-<arch>-<tag>.zip` with `ccx.exe` at
  the ROOT + `SHA256SUMS.txt` (GNU two-space) over all zips; the mac
  formula/install.sh are untouched. ci.yml: `make test`, `GOOS=windows
  build+vet ./...`, pwsh `Parser::ParseFile` over both scripts, and a
  windows-latest `go test ./...` job at `continue-on-error` — the FIRST
  execution of the windows code paths anywhere; its failures are evidence
  for the live checklist, not a broken build (unix `ps`-based ownership
  fixtures are expected to fail there until guarded).
- **Windows-tagged code cannot execute on the darwin checkout**: its gate
  is the windows build/vet + the plan's live checklist on the target
  machine; judge windows behavior by reasoning, and treat `GOOS=windows`
  IDE diagnostics during a Go edit as stale snapshots — trust command runs.
- First windows-latest `go test ./...` runs (2026-12-03/04, continue-on-error job): the stable set was 14 fixture/environment failures, zero failures in the new windows logic — perms assertions (windows chmod toggles only the read-only bit; 0600/0644 asserts fail, a writable file reports 0666), unix-only fixtures (`/bin/sleep` not found), real opener/editor fixtures (`/usr/bin/true` not found). All 14 GUARDED 2026-12-04 (each failure reason verified against the run log first, not blind-skipped): the all-perms `jsonfile/raw_test.go` rides a whole-file `//go:build !windows`, the other 12 are per-test `t.Skip`s carrying the reason — windows-test is green; the job stays continue-on-error (non-gating) by design. Recorded nuances: `TestStore_Permissions600` lives in `internal/clients/copilot` (not codex); `TestLoadProviders_MigrationWriteFailureTolerated` fails FIXTURE-side, not assertion-side — the 0500 read-only dir chmod does not block file creation on windows (the directory read-only attribute is not enforced), so the migration write succeeded and the "file stays legacy" assert failed. Plus one flake found and FIXED: `TestServeChatStream_OnFinish` measured TTFT=0s — a fast runner serves the whole in-memory loopback stream within one clock tick; the test now flushes headers BEFORE a 5ms delay to the first token, making TTFT deterministic on every platform's clock (clock granularity on windows runners is coarser than the synthetic stream).
