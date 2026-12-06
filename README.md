# ccx

**Switch Claude Code between API providers, GitHub Copilot, and ChatGPT — one binary, no separate proxy to install.**

[![Release](https://img.shields.io/github/v/release/ivangurin/ccx?style=for-the-badge)](https://github.com/ivangurin/ccx/releases)
[![License](https://img.shields.io/github/license/ivangurin/ccx?style=for-the-badge)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://go.dev)
[![Platform](https://img.shields.io/badge/platform-macOS%20%2B%20Windows%20%28amd64%2C%20arm64%29-lightgrey?style=for-the-badge)](https://github.com/ivangurin/ccx/releases/latest)

ccx manages provider profiles and model selection for Claude Code. Its built-in
local daemon translates the Anthropic Messages API for OpenAI-compatible APIs,
GitHub Copilot, and ChatGPT/Codex. Anthropic-compatible APIs connect directly,
without the daemon.

Choose a provider and model once; ccx updates Claude Code's settings and manages
the daemon for you. No separate router, Docker container, or Node.js sidecar.

## Why ccx?

- **One binary, no separate services to install.** CLI, daemon, translators,
  and OAuth flows are bundled together.
- **Speaks your provider's language.** The daemon translates the Anthropic
  Messages API into OpenAI chat/completions, the GitHub Copilot API or the
  ChatGPT Responses API. Anthropic-compatible providers are passed through
  untouched — no translation needed.
- **Careful with your setup.** A switch edits only model-related keys in
  Claude Code's `settings.json` — the env block, the model pin,
  `availableModels`, `modelSettings` and (with an `adviser`-flagged model)
  `advisorModel`; key order, your own blocks and values survive untouched,
  and whitespace is normalized to a 2-space indent with a trailing newline.
  If anything goes wrong mid-switch, the file is left alone and you stay on
  the previous provider.
- **No third-party relay.** ccx runs locally and sends requests directly to
  the selected provider. For OpenAI-compatible providers, the daemon forwards
  the token supplied by Claude Code rather than maintaining its own credential.
- **Subscriptions are first-class.** Sign in to GitHub Copilot or
  ChatGPT/Codex with `ccx auth <provider>`; ccx stores credentials per provider.

## Supported providers

| Protocol | Connects to | Authentication |
|---|---|---|
| `anthropic` | Anthropic-compatible APIs (z.ai, …), directly | API key/token — or none, your own Anthropic account |
| `openai` | OpenAI-compatible Chat Completions APIs, including corporate gateways | API key or token |
| `copilot` | GitHub Copilot | `ccx auth <provider>` |
| `codex` | ChatGPT/Codex (subscription) | `ccx auth <provider>` |

<details>
<summary>Provider notes</summary>

- **anthropic** — with a token: ccx writes it into settings.json on switch.
  Token-less and modelless — the plain Anthropic account (e.g.
  `base_url: https://api.anthropic.com`): Claude Code goes direct and
  authenticates with its own account. Several Anthropic keys can sit as
  several token-bearing modelless providers; switching between two of those
  swaps only the endpoint/token — every other settings.json entry survives.
- **copilot** — authenticate once with `ccx auth <key>` (GitHub OAuth device
  flow); ccx caches and refreshes the token after that.
- **codex** — authenticate once with `ccx auth <key>` (ChatGPT OAuth: the
  browser opens auth.openai.com, ccx catches the callback). Streaming only,
  and it always sends `store: false`.
- Auth is per-provider: credentials live in `~/.ccx/auth/<key>.json`, and
  `ccx auth` with no argument lists every provider's auth state. Two
  accounts of one protocol is just two providers:

  ```json
  "providers": {
    "gh-personal": {"name": "GitHub Copilot (personal)", "protocol": "copilot", "models": [...]},
    "gh-work":     {"name": "GitHub Copilot (work)",     "protocol": "copilot", "models": [...]}
  }
  ```

  `ccx auth gh-personal` and `ccx auth gh-work` each run their own GitHub
  login into their own store.
- **openai** — works with api.openai.com and corporate OpenAI-compatible
  gateways; your token is pass-through (see above). Gateways that block Go's
  default User-Agent are handled — ccx masquerades as a regular client.

</details>

## Install

macOS (Apple Silicon and Intel) via Homebrew:

```bash
brew install ivangurin/tap/ccx
```

The formula tracks the latest release and is updated automatically on every
`v*` tag. Upgrading: `brew upgrade ccx`. Uninstalling: `brew uninstall ccx`.

Or without Homebrew (Apple Silicon and Intel):

```bash
curl -fsSL https://raw.githubusercontent.com/ivangurin/ccx/main/install.sh | sh
```

Fetches the latest release and installs it to `/usr/local/bin/ccx`. Building
from source works too: clone the repo and `make install` (or `PREFIX=…
make install` for another location).

Uninstall:

```bash
curl -fsSL https://raw.githubusercontent.com/ivangurin/ccx/main/uninstall.sh | sh
```

Stops the daemon (best-effort) and removes the binary only — `~/.ccx` with
your providers, state and logs stays untouched, and so does the one-time
settings backup `~/.claude/settings.json.bak`.

### Windows (amd64 and arm64, PowerShell — no WSL needed)

Install with one line:

```powershell
powershell -c "irm https://raw.githubusercontent.com/ivangurin/ccx/main/install.ps1 | iex"
```

Fetches the latest release, verifies the zip against the release's
`SHA256SUMS.txt`, installs `ccx.exe` to `%USERPROFILE%\bin` and adds that
directory to your USER PATH (the script sets it automatically — restart the
terminal afterwards, then run `ccx version`). The uninstall twin:

```powershell
powershell -c "irm https://raw.githubusercontent.com/ivangurin/ccx/main/uninstall.ps1 | iex"
```

Removes the binaries only. `%USERPROFILE%\.ccx` (providers, credentials,
state, logs) stays and must be deleted manually; if ccx currently manages
your Claude Code settings, run `ccx restore` before uninstalling.

Manual fallback: download `ccx-windows-<arch>-<tag>.zip` (`amd64`/`arm64`)
from [GitHub releases](https://github.com/ivangurin/ccx/releases), unzip,
put `ccx.exe` on PATH — exactly what the script above automates (target
dir and the USER-scope PATH entry included).

If PowerShell refuses to run the downloaded script (`running scripts is
disabled on this system` — ExecutionPolicy), run it as `powershell
-NoProfile -ExecutionPolicy Bypass -File install.ps1`; if SmartScreen
warns on the first `ccx.exe` run (the release binary is unsigned), pick
"More info → Run anyway". Corporate proxies: ccx reads proxy settings
only from the environment (`HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`) — set
them as user environment variables if the machine needs a proxy.

Updating: `ccx update` is the everyday updater (windows only). It fetches
the latest release, verifies the checksum, replaces itself in place — the
daemon is stopped for the swap and restarted after — and prints
`ccx is up to date` when there is nothing newer. On macOS, updates go
through Homebrew instead.

Claude Code's settings live at `%USERPROFILE%\.claude\settings.json`
(the Windows counterpart of `~/.claude/settings.json`), ccx's own data at
`%USERPROFILE%\.ccx`.

## Quick start

```bash
ccx init            # create ~/.ccx/providers.json: imports + provider templates
ccx edit            # configure your providers and models in $EDITOR
ccx auth <provider> # Copilot / ChatGPT only: replace <provider> with your provider key
ccx                 # interactive menu: pick a provider and model
claude              # start a new Claude Code session
```

`ccx init` creates provider templates (OpenAI, Copilot, ChatGPT Codex) and
imports what it can find in your current setup. Add API credentials with
`ccx edit`, or sign in with `ccx auth <provider>` for Copilot / ChatGPT.
The provider is the key in `providers.json`; `ccx list` shows your choices.
To switch without the menu: `ccx use <provider> [model]`. The daemon starts
automatically when needed.

**Switch before starting Claude Code.** Running sessions may retain the previous
environment, and switching providers interrupts active daemon requests. Start a
new Claude Code session after switching.

## Configuration

Everything lives in `~/.ccx/providers.json`. Connection fields (`base_url`,
`auth_token`, …) sit directly in the provider entry — no nested
protocol blocks — and `protocol` decides which of them are meaningful:

```jsonc
{
  "providers": {
    "zai": {
      "name": "z.ai",
      "protocol": "anthropic",
      "base_url": "https://api.z.ai/api/anthropic",
      "auth_token": "<token>",
      "models": [
        {
          "id": "glm-5.3", 
          "label": "GLM 5.3",   
          "default": true
        },
        {
          "id": "glm-5.3-flash",   
          "label": "GLM 5.3 Flash"
        }
      ]
    },
    "work": {
      "name": "Work gateway",
      "protocol": "openai",
      "base_url": "https://…/v1",
      "auth_token": "<token>",
      "models": [
        {
          "id": "work model", 
          "label": "Work Model", 
          "default": true
        }
      ]
    }
  }
}
```

### Credentials from environment variables

For `anthropic` and `openai`, `auth_token` can reference an
exported environment variable instead of containing the secret:

```json
{"auth_token": "$WORK_API_TOKEN"}
```

`${WORK_API_TOKEN}` also works. The variable must be available to the ccx
process and non-empty; otherwise the switch fails before restarting the daemon
or changing settings. Only whole-value references are expanded, not inline
substitutions.

This keeps the secret out of `providers.json`, **not off disk**: on switch,
the resolved credential is written to Claude Code's `settings.json`.

### Path overrides

The two data-file paths can be rerouted per invocation — for a second,
isolated ccx install (a different providers.json and a different
settings.json to switch):

```bash
ccx --providers-file ~/work/ccx-providers.json --settings-file ~/work/claude-settings.json use zai
ccx list --providers-file=~/work/ccx-providers.json   # --flag=value also works
```

The flags are global: they ride on any command (`use`, `status`, `restore`,
`serve`, …) at any position, and a daemon spawned by the switch inherits the
same paths. Precedence: flag > the `CCX_PROVIDERS` / `CCX_SETTINGS` env
vars > the defaults (`~/.ccx/providers.json`,
`~/.claude/settings.json`). Without the flags nothing changes. `state.json`
and everything else under the ccx home has no flag — move the whole data
root with `CCX_HOME` instead.

### Fields

**Provider** — the map key is what you type in `ccx use <key>`:

| Field | Type | Required | Default | Meaning |
|---|---|---|---|---|
| `protocol` | string | **yes** | — | `anthropic` / `openai` / `copilot` / `codex` |
| `name` | string | no | — | display name (menus, `ccx list`) |
| `base_url` | string | for `anthropic` / `openai` | — | upstream URL; `copilot` / `codex` have fixed endpoints and don't use it |
| `auth_token` | string | for `openai`; optional for `anthropic` | — | the credential — the only one; sent upstream as `Authorization: Bearer`, written to settings.json on switch; may be a whole-value env reference `$NAME` / `${NAME}`; an `anthropic` provider without it writes no credential — Claude Code authenticates with its own account; for `copilot` / `codex` any placeholder works (they own the real one) |
| `disable_nonessential_traffic` | bool | no | `false` | pins `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` in settings.json on switch; false/absent → the var is wiped (the key is ccx-owned — a manual value or a leftover from an older ccx dies) |
| `experimental_agent_teams` | bool | no | `false` | pins `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1` on switch; false/absent → the var is wiped |
| `models` | list | no | — | the provider's models (see below); a provider may carry none at all — a modelless provider: the switch pins nothing model-related, the menu and `ccx use <key>` switch directly, `ccx list` prints "(no models — Claude Code defaults)" |

**Model** — `label` is what menus and `ccx list` show, `id` is what
`ccx use <provider> <model>` accepts (exact match):

| Field | Type | Required | Default | Meaning |
|---|---|---|---|---|
| `id` | string | **yes** | — | the real model id: written to settings.json, accepted by `ccx use` |
| `label` | string | no | the `id` | display text in the menu and `ccx list` |
| `default` | bool | no | `false` | selected when no model is specified (`ccx use <provider>`, menu Enter) |
| `max_context_tokens` | int | no | — | caps the context window Claude Code believes it has (drives the `CLAUDE_CODE_MAX_CONTEXT_TOKENS` env trio); unset → the trio is wiped |
| `effort` | string | no | — | written verbatim into `modelSettings`.<bare id>`.effortLevel` for every model carrying it (docs: the key accepts `low`/`medium`/`high`/`xhigh`; `max` is session-persistent only — ccx writes what the config says); no effortful models → the whole `modelSettings` key is wiped |
| `haiku` / `sonnet` / `opus` / `fable` | bool | no | `false` | role flags for the Claude Code `ANTHROPIC_DEFAULT_*_MODEL` family: a set flag pins this model's id into that role's env var (`haiku` also drives Claude Code's background traffic); the first model in the list carrying a role wins, all four may sit on one model; no model carries a role → its var is absent (a leftover is wiped) |
| `subagent` | bool | no | `false` | the first model in the list carrying the flag pins `CLAUDE_CODE_SUBAGENT_MODEL` to its id (verbatim, a `[1m]` suffix stays); no subagent model → the var is wiped |
| `adviser` | bool | no | `false` | ANY model carrying the flag pins `CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL=1` (the experimental advisor tool gate; no adviser model → the var is wiped); the first model carrying it also pins the `advisorModel` settings key to the role alias it carries, checked in the order `fable` → `opus` → `sonnet` → `haiku` — no role flag on it → the existing `advisorModel` value is left untouched |

**`daemon` block** — optional, top-level; read by the switcher, which spawns
the daemon with these parameters:

| Field | Type | Required | Default | Meaning |
|---|---|---|---|---|
| `port` | int | no | `4567` | daemon port; actual precedence: `--port` flag > `CCX_PORT` env > `daemon.port` > 4567 |
| `debug` | bool | no | `false` | spawn the daemon with debug logging and request dumps in the daemon log |

## What ccx does with your settings.json

Of Claude Code's home (`~/.claude`) only `settings.json` is ever touched —
edited in place, never moved or re-sorted (`CCX_SETTINGS` points it
elsewhere). A switch changes exactly this:

- **The env block.** `ANTHROPIC_BASE_URL` + the credential (or the upstream
  URL for a direct `anthropic` provider), the model pin `ANTHROPIC_MODEL`,
  the ccx-owned context keys, the `ANTHROPIC_DEFAULT_*_MODEL`
  role vars for the models flagged `haiku`/`sonnet`/`opus`/`fable`, the
  subagent var for the model flagged `subagent`, the advisor-tool var for a
  provider with any `adviser`-flagged model, and the provider flag vars
  (`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`,
  `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS`) for a provider with the matching
  bool fields set — those keys are ccx-owned: a true field pins the var to
  `"1"`, false/absent wipes it. Stale
  `ANTHROPIC_*` keys are swept; your own variables (`API_TIMEOUT_MS`, MCP
  tokens, …) survive untouched — an always-env key you set by hand keeps
  its value.
- **The effort map.** Every model carrying `effort` lands in
  `modelSettings`.<bare id>`.effortLevel` — per model, not env-wide, so the
  level follows the model through mid-session `/model` switches (needs
  Claude Code v2.1.251+). The key is owned wholesale: each switch replaces
  it with the current provider's entries; a provider without effortful
  models wipes it. The legacy env carrier `CLAUDE_CODE_EFFORT_LEVEL` is no
  longer written — a leftover from an older ccx dies on the first switch.
- **The advisor.** Any `adviser`-flagged model turns the experimental
  advisor tool on (`CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL=1`); a
  provider with no adviser model wipes the var. The `advisorModel` settings
  key carries the alias (`fable`/`opus`/`sonnet`/`haiku`) of the provider's
  first `adviser`-flagged model. The key is not ccx-owned: a provider with
  no adviser model — or one whose adviser model carries no role flag —
  leaves the existing value untouched.
- **The model pin.** The top-level `model` key and the `ANTHROPIC_MODEL` env
  carry the chosen model — new sessions start on it; `ANTHROPIC_DEFAULT_MODEL`
  carries the provider's `default`-flagged model (the chosen one when no
  model is flagged) — the `/model` picker's "Default" option resolves to it.
  `availableModels` lists ALL the provider's models: the picker offers each
  of them and hides the built-in families none of them map to (Fable, …).
  `enforceAvailableModels` is not written — with it on, Claude Code ignores
  `ANTHROPIC_DEFAULT_MODEL`. Switching models mid-session is allowed.

**Formatting.** After every switch the file is pretty-printed: a 2-space
indent and a single trailing newline. Only whitespace is normalized — key
order, your own blocks and values are never re-sorted or re-marshaled, and
the canonical form is stable (a second switch changes nothing). The
one-time backup still keeps the original byte-for-byte.

**The one-time backup.** The first switch freezes the original file to
`~/.claude/settings.json.bak` (0600) and later switches never overwrite it.
`ccx restore` copies the backup back and stops the daemon.

**Failure handling.** The file is edited only after the new daemon has
passed its health check; if anything fails mid-switch, settings.json stays
as it was and you remain on the previous provider.

## How it works

Claude Code always talks the Anthropic Messages API. ccx makes sure those
requests reach your provider in its own language:

```mermaid
flowchart LR
    CC["Claude Code"] -->|"direct, no daemon"| A["Anthropic-compatible API"]
    CC -.->|"Anthropic Messages API"| D["ccx daemon<br>127.0.0.1:4567"]
    D -->|"chat/completions"| O["OpenAI-compatible<br>gateway"]
    D -->|"Responses API"| X["ChatGPT · codex"]
    D -->|"Copilot API"| C["GitHub Copilot"]
    
```

Switching providers means `ANTHROPIC_BASE_URL` in `settings.json` changes:
translated protocols (openai/copilot/codex) point at the local daemon, while
an `anthropic` provider goes straight to the upstream URL — no daemon
involved.

<details>
<summary>The fine print: daemon lifecycle, credentials, failure handling</summary>

- **Switching restarts the daemon.** For translated protocols, `ccx use`
  spawns a fresh daemon with the new provider as a launch parameter
  (`ccx serve --daemon --provider <key> --port <port>`) and waits for its
  health check. The daemon builds and verifies the route *before* it starts
  listening — a healthy `/health` means startup checks passed, not that every
  upstream model can generate a response. Only after the health check passes
  is `settings.json` touched; if the daemon never comes up, the switch
  is cancelled, the file stays as it was, and you remain on the previous
  provider.
- **In-flight requests die on a switch.** A restart drops ongoing SSE
  streams — an accepted trade-off of the restart-based switching semantics.
- **anthropic goes direct.** The upstream `base_url` and credential are
  written straight into `settings.json`, and the unused daemon is stopped
  (best-effort). A pure key swap between two modelless `anthropic` providers
  (e.g. several Anthropic keys as several providers) changes only
  `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN` — model pins and every other
  setting survive; any other switch applies the full replacement described
  above.
- **Who holds which credential:** for `openai` the token is pass-through —
  settings.json gets the provider's own token, Claude Code sends it with
  every request, and the daemon forwards it upstream unchanged, holding no
  secret of its own. `copilot` and `codex` own their credentials
  (`~/.ccx/auth/<key>.json`, written by `ccx auth <key>`), so any placeholder
  bearer works from Claude Code's side. The codex store stays
  `auth.json`-compatible: a hand-made symlink of `auth/<key>.json` onto the
  codex CLI's own `~/.codex/auth.json` keeps both tools reading one login.
- **Model pinning.** A switch pins the chosen model (top-level `model`,
  `ANTHROPIC_MODEL`) and the provider's default (`ANTHROPIC_DEFAULT_MODEL` —
  the `default`-flagged model, the chosen one when none is flagged): the
  picker's "Default" option resolves to it instead of the built-in account
  default, while new sessions start on the chosen model (`ANTHROPIC_MODEL`
  outranks the variable). The `/model` picker lists the provider's models
  (`availableModels` = the whole list) — switching models mid-session there
  is allowed. The `ANTHROPIC_DEFAULT_*_MODEL` role vars come from the
  per-model `haiku`/`sonnet`/`opus`/`fable` flags in providers.json (the
  first flagged model wins); any `ANTHROPIC_*` key the current switch does
  not produce is wiped.

</details>

## Troubleshooting

- **Copilot or ChatGPT requires authentication:** run `ccx auth <provider>`
  using the provider key from `ccx list`.
- **Claude Code still uses the previous provider:** start a new Claude Code
  session after switching; an existing session may retain its old environment.
- **The local daemon is unavailable:** check `ccx status` and the latest log
  in `~/.ccx/logs/`. For a translated provider, select it again with
  `ccx use <provider>` to restart the daemon. This interrupts active requests.
- **The daemon is healthy but a model fails:** run
  `ccx test --provider <provider>` to validate that provider and probe its models.
  This sends real requests (usage charges may apply), uses temporary daemons,
  and does not change Claude Code's settings.
- **Return to your original configuration:** run `ccx restore`, then start a
  new Claude Code session. The backup is the snapshot from the first switch,
  not the previous provider selection.

## Commands

| Command | What it does |
|---|---|
| `ccx` | interactive menu: provider → model |
| `ccx init [--force]` | create providers.json (import from settings/env) |
| `ccx edit` | open providers.json in `$EDITOR` (alias: `ccx -e`) |
| `ccx list` | providers and models — model rows show their labels (alias: `ccx -l`) |
| `ccx status` | active provider/model and daemon health (alias: `ccx -s`) |
| `ccx test [--provider <key> | -p <key>]` | validate configuration and probe models with real requests through temporary daemons; usage charges may apply |
| `ccx use <provider> [model]` | switch (alias: `ccx <provider> [model]`) |
| `ccx serve [--daemon] [--debug] --provider <key> [--port N]` | run the daemon in the foreground (`--debug`: debug-level logging — the format stays env-driven — and request dumps into the unified daemon log as `kind=reqdump` lines) |
| `ccx stop` | stop the daemon |
| `ccx restore` | restore the original settings.json from the one-time backup (`~/.claude/settings.json.bak`, frozen at the first switch); stops the daemon |
| `ccx auth [provider]` | login flow for the provider's protocol (copilot device flow / codex OAuth); no argument — auth state of every provider |
| `ccx update` | self-update from GitHub releases (windows only): checksum-verified download, in-place replace, daemon restart |
| `ccx version` / `ccx help` | version (alias: `ccx -v`) / help |
| `ccx completion <shell>` | shell completion script (zsh/bash/fish/powershell) |

MIT License — see [LICENSE](LICENSE).
