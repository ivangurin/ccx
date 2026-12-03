# Windows port (personal) + GitHub-release distribution — design

Date: 2026-12-03
Status: draft for approval

## Intent and why

The owner is getting a second, work computer running Windows and needs the
same ccx provider-switching functionality there: a native Windows binary
(no WSL layer), installed and updated from this repo's GitHub releases.
Scope is personal — one machine, the owner's own use; no public packaging
or support surface.

Verified live (2026-12-03): `GOOS=linux go build ./...` fails on exactly
one line (`syscall.Getsid` in the daemon launch snapshot — WSL would be a
near-zero port, rejected below); `GOOS=windows go build ./...` fails on
`flock` (`unix.Flock`) and `spawn` (`SysProcAttr{Setsid}`), and
`syscall.Kill` does not exist on windows, so the switcher's stop ladder
and the `ownsCCX` identity check need windows counterparts too.

## Goals

- ccx compiles natively for windows/amd64 (and windows/arm64) from the
  existing tag-driven release flow; the release carries a windows zip
  next to the mac zips. Install = download the zip, put `ccx.exe` on PATH.
- Feature parity for the owner's use, identical semantics: init/use/
  list/status/test/auth/edit/stop, the menu TUI, direct anthropic
  profiles, daemon-served translated profiles (openai/copilot/codex),
  model pinning and settings.json management, one-time backup/restore.
- Darwin/linux behavior is unchanged: the live Mac daemon must not
  regress (flock/spawn/switcher unix bodies keep byte-identical
  behavior).
- No silent rot: the windows build is checked on every push.

## Non-goals

- No public packaging channels (scoop manifest, winget, Chocolatey).
- No installer/MSI. (Superseded 2026-12-03, owner request — Task 13: the
  windows `install.ps1`/`uninstall.ps1` DO ship, PATH-editing included;
  the manual zip download stays the documented fallback. The original
  "no PATH-editing script — the owner manages PATH" line is void.)
- No windows-runner test runs in CI: tests keep running on darwin;
  windows-only code paths are compile-checked, behavior is verified
  live on the target machine (see checklist).
- The owner's `statusline.sh` (a bash script reading `~/.ccx/state.json`)
  is out of scope — on Windows the owner adapts it separately if wanted.
- No changes to providers.json/state.json/settings.json schemas.

## Anti-goals

- Any semantic divergence between OSes (different exit codes, hint
  texts, state files, lock semantics, stop guarantees).
- Any regression risk to the darwin unix bodies of flock/spawn/switcher.

## Constraints

- Zero new dependencies: `golang.org/x/sys` is already a direct dep and
  its `windows` package carries everything needed (`LockFileEx`,
  `OpenProcess`, `TerminateProcess`, `QueryFullProcessImageName`,
  `DETACHED_PROCESS`, `CREATE_NEW_PROCESS_GROUP` — verified: stdlib
  `syscall` on windows has only `CREATE_NEW_PROCESS_GROUP`, the rest
  live in x/sys/windows).
- The suite stays green on darwin (`make test`, ≥80% coverage).
- Windows-only paths cannot be unit-tested from the Mac — the design
  accepts compile-check + live verification for them.
- Claude Code on Windows keeps its settings at
  `%USERPROFILE%\.claude\settings.json` — `os.UserHomeDir()` resolves
  there already, no path code changes.
- Corporate Windows machine: everything ccx listens on binds 127.0.0.1
  (daemon port, OAuth callback ports), which Windows Firewall exempts —
  no firewall prompts expected.
- The codex OAuth flow stays allow-list-gated exactly as today (the
  callback server itself is portable; only the browser opener differs).
- Corporate posture on the target machine: NO restrictions
  (owner-confirmed 2026-12-03 — admin rights, SmartScreen not
  triggering); the `rundll32` opener and the plain-zip download stand.
  The codex login's printed-URL fallback stays as the degradation path
  regardless.

## Approaches considered

1. **WSL2 + a linux build** — `GOOS=linux` needs a one-line fix (guard
   `Getsid` in the snapshot). Cheapest by far, but it binds the owner to
   running Claude Code inside WSL with its own `~/.claude` inside the
   VM; the realistic workflow on the corporate machine is native Windows
   Claude Code. Rejected.
2. **Native port, build-and-copy** — `GOOS=windows go build` on the Mac,
   copy the exe. Works, but every update is a manual hunt for the right
   binary; the owner explicitly wants GitHub-release updates. Rejected.
3. **Native port + release pipeline asset (chosen)** — port the five
   platform seams behind build tags, extend release.yml with windows
   zips, add a push-time windows compile check.

## Decided (the how-calls)

### 1. Per-OS file split behind build tags

`//go:build windows` / `//go:build !windows` pairs; compile-time syscalls
are never branched at runtime (they don't compile). This introduces the
repo's build-tag convention; the portable body stays in the base file.

- **`internal/pkg/flock`** — `flock.go` keeps the API (TryLock/Lock/
  Unlock, ErrLocked/ErrTimeout, permanent mutex file, 0600) and the
  file plumbing; the body splits into `flock_unix.go` (the existing
  `unix.Flock` code, `!windows`, byte-identical behavior) and
  `flock_windows.go`: `windows.LockFileEx` — exclusive; blocking for
  `Lock`, `LOCKFILE_FAIL_IMMEDIATELY` for `TryLock` (contention failure
  maps to `ErrLocked`, matching `EWOULDBLOCK`). Kernel releases the lock
  when the handle closes — the auto-release-on-death invariant holds.
- **`internal/pkg/spawn`** — the portable body (log redirect, reaper,
  Child/Done, WaitForStartup) stays; only the `SysProcAttr` line moves
  into `spawn_unix.go` (`Setsid: true`) / `spawn_windows.go`
  (`CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP`).
  stdin nil, stdout/stderr → `daemon-<launch time>.log` unchanged.
- **`internal/services/switcher/daemon.go`** splits three pieces:
  - `pidAlive`: unix keeps `syscall.Kill(pid, 0)` + the EPERM branch;
    windows: `OpenProcess(SYNCHRONIZE|PROCESS_QUERY_LIMITED_INFORMATION)`
    — non-nil handle = alive, `ERROR_ACCESS_DENIED` = alive
    (foreign/protected), preserving the EPERM semantics. Pids recycle
    aggressively on Windows — the `ownsCCX` identity check below stays
    the load-bearing gate, exactly as `ps comm` is on unix.
  - **stop escalation ladder**: the unix ladder (builder-verified
    against daemon.go) is healthcheck (no-op for a stopped daemon) →
    ownership gate → graceful POST `/admin/stop` → port-wait (10s) →
    SIGTERM (2s) → SIGKILL (2s) → final "still responding" error — the
    graceful step is ALREADY the POST on unix (`postStop` carries the
    X-Ccx marker + loopback Host, reuse unchanged). Windows mirrors it
    verbatim minus the signal step: detached processes receive no
    console signals, so after the port-wait budget expires the
    escalation goes straight to `TerminateProcess` with the same
    kill-wait budget and the same final error. All timing constants are
    the existing vars, not new numbers — a long SSE drain gets the
    identical graceful budget on both OSes.
  - `ownsCCX` process identity: unix keeps `ps -p <pid> -o comm=`;
    windows: `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` +
    `QueryFullProcessImageName` → basename-level identity matching the
    unix granularity: `strings.EqualFold(filepath.Base(imagePath),
    filepath.Base(os.Executable()))` (both names carry `.exe`; Windows
    names are case-insensitive). Full-path equality was considered and
    rejected — it would make a daemon started by a different copy of
    ccx.exe (dev build vs installed copy) unstoppable where unix stops
    it, a stop-guarantee divergence the anti-goals forbid.
- **`internal/app`** — the launch snapshot's `Getrlimit`/`Getsid` fields
  move behind per-OS snapshot files: the `!windows` file keeps BOTH
  fields via `x/sys/unix` (stdlib `syscall.Getsid` is darwin-only —
  x/sys v0.49.0 carries it for linux and darwin alike, so GOOS=linux
  compiles too; builder-verified), the windows file logs pid/ppid/debug
  only. The snapshot exists for forensics — log what the OS actually
  answers.
- **`internal/cli/command_auth.go`** — `openBrowser` gains the windows
  branch: `rundll32 url.dll,FileProtocolHandler <url>` (no shell —
  `cmd /c start` mangles `&` in the authorize URLs); `launchOpener`
  takes an args slice (rundll32 needs its dll+protocol arguments).
- **`internal/cli/command_edit.go`** — editor fallback per OS: `vi`
  stays on unix, `notepad` on windows (runtime.GOOS branch, the same
  precedent openBrowser uses).

### 2. jsonfile rename retry

`os.Rename` on windows does `MoveFileEx(MOVEFILE_REPLACE_EXISTING)` —
replacement works — but fails while another process holds the target
open (sharing violation: antivirus, indexer). Add a small retry (≈3
attempts, short backoff) to the atomic write, unconditional — harmless
on unix.

### 3. Release pipeline

release.yml builds windows/amd64 + windows/arm64 alongside the darwin
pair; zip `ccx-windows-<arch>-<tag>.zip` with the binary at the ROOT as
`ccx.exe` (the formula lesson generalizes: a per-arch build name at the
zip root breaks consumers). `install.sh` and the Homebrew formula stay
mac-only, untouched. Release-notes process unchanged. The workflow also
publishes `SHA256SUMS.txt` over all zips (additive — §7's updater
verifies against it).

### 4. Rot guard

A minimal `ci.yml` on push to main: `make test` + `GOOS=windows go
build ./...` + `GOOS=windows go vet ./...` (cross-compiled from an
ubuntu runner — no windows runner needed). The repo has no CI today;
this is the deliberately cheap version and can be dropped if the owner
prefers tag-time-only checks.

### 5. Signals

`signal.Notify(SIGINT, SIGTERM, SIGHUP)` compiles on windows; only
Ctrl+C ever fires there — accepted (the daemon is detached; a console
close kills hard after Windows' own grace period, the same class as
SIGKILL). No code change.

### 6. TUI

Correction of the original premise (peer review, 2026-12-03):
`x/term.MakeRaw` on windows drives the INPUT handle and SUCCEEDS — the
numbered fallback is unreachable there. The real gap was
ENABLE_VIRTUAL_TERMINAL_PROCESSING on the OUTPUT handle, which classic
conhost defaults OFF and nobody set — the repaint sequences would print
as raw characters. That gap is the console package's job (Task 14): VT
output mode plus the UTF-8 codepages, prepared globally from
`cli.Execute` with a restore on exit (final-review ruling, 2026-12-04).
What stays live-verify-only: rendering in both conhost and Windows
Terminal on the machine's default codepage.

### 7. ccx update (owner decision, 2026-12-03 — WINDOWS-ONLY command)

The owner picked an in-product updater over a README stop-then-replace
procedure, and (second owner decision, same day) ruled the command
WINDOWS-ONLY: on darwin the command is not registered at all — and
because the root command accepts arbitrary args and forwards unknown
first args to `use` (the provider shortcut, cli.go), `ccx update` on a
mac fails like any unknown provider key (`ccx use update`), NOT as
cobra's "unknown command". Mac updates stay brew-only, and the
Cellar-overwrite wart disappears.

Shape: the portable core lives in an untagged package so it compiles
(and is unit-tested) on darwin too; only the command registration and
the self-replace tail carry `//go:build windows`.

- The core fetches `releases/latest` from the GitHub API
  (unauthenticated — 60 req/hr per IP is ample for one user), strips
  the `v` prefix, compares with the baked `cli.Version`; a `dev` build
  always updates (a note says so); equal versions → "already up to
  date".
- Asset pick: `ccx-windows-<goarch>-<tag>.zip` (the command only ever
  runs on windows, so no GOOS→asset-name aliasing exists).
- The core verifies the download against `SHA256SUMS.txt` from the same
  release, refusing a mismatch BEFORE any local side effect — the sums
  cover the ZIP asset itself, so verification runs on the zip bytes.
- Extraction (amendment 2026-12-03, after the Task 8 implementer caught
  the gap): after verification, `updater.ExtractExe` (stdlib
  `archive/zip`) extracts the zip's ROOT `ccx.exe` entry — the bytes
  that reach the image slot; a zip without that entry is an error
  naming the entries found. No extraction, no install.
- The windows tail: stop the daemon best-effort (the home-scoped
  ownership gate as in `ccx stop`; quiet when not running, an error on
  a foreign daemon) → replace the image at `os.Executable()` with the
  EXTRACTED bytes via rename-aside (`ccx.exe` → `ccx.exe.old`, new in
  place, old deleted best-effort) — rename-aside succeeds even against
  a running image, so a skipped stop cannot brick the binary. Any
  network, verification, or extraction failure exits before the daemon
  stop: no half-swap.
- Post-swap (fix round 2, 2026-12-03): the tail restarts the daemon for
  the state.json provider, best-effort — a failed restart does not fail
  the update; the closing output carries the recovery hint (`ccx use
  <provider>`) instead.
- This one-OS command split is the owner's explicit exception to the
  anti-goal on OS divergence.

## Left to the builder

- Exact x/sys/windows call shapes and error codes (LockFileEx argument
  plumbing, the contention error identity, TerminateProcess exit code,
  QueryFullProcessImageName buffer sizing).
- Test strategy for windows-tagged files: GOOS=windows compile/vet only
  (no unit tests possible from the Mac); the fixtures that shell out to
  `ps` stay darwin/linux-only by construction.
- The live verification checklist for the target machine:
  `ccx init` → `ccx use` direct anthropic → `ccx use` a translated
  provider (daemon spawns, /health answers, settings written) →
  mid-session switch back → `ccx auth codex` (browser + callback) →
  menu TUI arrows/filter → `ccx stop` (graceful via /admin/stop) →
  a foreign-daemon refusal probe → `ccx update` end-to-end (download,
  verify, self-replace; a second run reports up to date).
- A short README paragraph for Windows install/update from releases,
  including the "ccx stop before replacing ccx.exe" step — Windows
  cannot overwrite an exe whose image a live daemon still runs from
  (Access denied), unlike the mac inode swap.
