# Windows Port Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** ccx compiles and runs natively on windows/amd64+arm64 with identical semantics, ships as release zips, and gains a windows-only `ccx update` that self-installs from GitHub releases.

**Architecture:** five platform seams (flock, spawn, switcher stop ladder, app launch snapshot, browser/editor openers) move behind `//go:build windows` / `!windows` file pairs; unix bodies stay byte-identical. A portable `updater` package carries the release-fetch/verify logic (unit-tested on darwin); only the command registration and the self-replace tail are windows-tagged. release.yml gains windows zips + `SHA256SUMS.txt`; a minimal ci.yml guards the windows build from rot.

**Tech Stack:** Go 1.27, `golang.org/x/sys/windows` (already a direct dep), cobra, GitHub Actions, httptest fakes.

**Spec:** `docs/superpowers/specs/2026-12-03-windows-port-design.md` (the plan argues from the spec; executors read both).

## Global Constraints

- Zero new dependencies: everything windows-side comes from `golang.org/x/sys/windows` (v0.49.0, direct dep).
- Darwin/linux behavior of every existing command stays identical (the live Mac daemon must not regress); the only observable unix change is the jsonfile rename retry (harmless on unix).
- The suite stays green on darwin: `make test`, coverage ≥80% (`-coverpkg=./...`).
- Windows-tagged code cannot be unit-tested on the Mac — its gate is `GOOS=windows go build ./...` plus the spec's live checklist on the target machine.
- `install.sh` and the Homebrew formula stay mac-only, untouched.
- All artifacts (code, comments, commits) in English; conversation in Russian. No `Co-Authored-By` trailer.
- Pre-commit hook runs golangci-lint (new-from-rev) — keep every commit lint-clean.
- Windows CI guard is `GOOS=windows go build ./...` AND `GOOS=windows go vet ./...` (Task 10's second amendment, 2026-12-03: `internal/app/app_signals_test.go` — which pins unix signals via stdlib `syscall` — carries `//go:build !windows`, so windows vet passes; the original build-only wording is superseded and ci.yml ships both steps).

## Review Focus

The failure modes the spec implies but no Mac-runnable test can fully exercise:

1. **A SHA256SUMS mismatch must abort BEFORE any local effect** — no daemon stop, no file touched; a person expects the old binary intact after a failed update. Pinned: Task 8's `updateFlow` mismatch test (replace stub NOT called, exit 1).
2. **A `dev` build must not answer "up to date"** — the baked `cli.Version` is literally `dev` outside releases; comparing it lexically against `v…` tags would lie. Pinned: Task 7 `NeedsUpdate("dev", …) → true` + Task 8's dev-flow test.
3. **LockFileEx contention must map to `ErrLocked`**, not a fatal error — else every concurrent switch dies with a stack instead of the normal "already locked" hint. Not unit-testable on darwin; live probe on the windows machine (two parallel `ccx use` — the second gets the usual busy error). Task 1 keeps the `ErrLocked` mapping explicit in the windows file.
4. **ownsCCX must compare BASENAMES, not full paths** — a daemon started from a moved/renamed copy of ccx.exe must remain stoppable, matching unix `ps comm` granularity. Live probe on the windows machine; Task 3 pins the `EqualFold(filepath.Base(…))` shape in code.
5. **The stop ladder's graceful budget must stay 10s (`portWait`) on windows** before the hard kill — a long SSE drain survives it identically. Pinned by the existing switcher ladder tests (`SetWaitTimingsForTest`) staying green through Task 3; the windows file reuses the same timing vars.

---

### Task 1: flock gains a windows backend behind build tags

**Files:**
- Modify: `internal/pkg/flock/flock.go` (acquire keeps file plumbing, calls the new seam)
- Create: `internal/pkg/flock/flock_unix.go` (`//go:build !windows`)
- Create: `internal/pkg/flock/flock_windows.go` (`//go:build windows`)
- Test: existing `internal/pkg/flock/flock_test.go` must stay green (behavior-preserving refactor)

**Interfaces:**
- Consumes: nothing new.
- Produces: `func lockFile(f *os.File, nb bool) error` (package-private seam; returns `flock.ErrLocked` on contention, wrapped error otherwise). TryLock/LockWait/Unlock API and `LockPoll` unchanged.

- [ ] **Step 1: Refactor `acquire` in `flock.go`** — delete the `unix.Flock` body and the `golang.org/x/sys/unix` import; the contention branch becomes: `if err := lockFile(file, nb); err != nil { _ = file.Close(); if errors.Is(err, ErrLocked) { return nil, ErrLocked }; return nil, fmt.Errorf("flock: lock %s: %w", path, err) }`. The mkdir/OpenFile/`Lock` parts stay as-is.

- [ ] **Step 2: Create `flock_unix.go`** with the moved body verbatim:

```go
//go:build !windows

package flock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// lockFile — flock(2): exclusive, LOCK_NB when nb. Contention (EWOULDBLOCK)
// maps to ErrLocked; the kernel drops the lock when the fd closes.
func lockFile(f *os.File, nb bool) error {
	how := unix.LOCK_EX
	if nb {
		how |= unix.LOCK_NB
	}
	if err := unix.Flock(int(f.Fd()), how); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return ErrLocked
		}

		return fmt.Errorf("flock: flock: %w", err)
	}

	return nil
}
```

- [ ] **Step 3: Create `flock_windows.go`**:

```go
//go:build windows

package flock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// lockFile — LockFileEx on byte 0: exclusive, failing immediately on
// contention (TryLock semantics; LockWait polls TryLock, there is no
// blocking call in this package). The kernel releases the lock when the
// handle closes — the auto-release-on-death invariant holds.
func lockFile(f *os.File, nb bool) error {
	how := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if nb {
		how |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, ol); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return ErrLocked
		}

		return fmt.Errorf("flock: LockFileEx: %w", err)
	}

	return nil
}
```

(If `windows.ERROR_LOCK_VIOLATION` did not exist in x/sys v0.49.0, the fallback was `syscall.Errno(33)` — peer-review correction; the constant DOES exist (zerrors_windows.go:186) and Task 1 uses it — no fallback shipped.)

- [ ] **Step 4: Run the existing tests** — `go test ./internal/pkg/flock/... -count=1`. Expected: PASS (unix behavior unchanged).

- [ ] **Step 5: Windows compile check** — `GOOS=windows go build ./internal/pkg/flock/`. Expected: exit 0 (the four `unix.LOCK_*` errors from the spec's probe are gone).

- [ ] **Step 6: Commit** — `git add internal/pkg/flock && git commit -m "ccx: flock gains a windows LockFileEx backend behind build tags"`

### Task 2: spawn detaches per-OS

**Files:**
- Modify: `internal/pkg/spawn/spawn.go:72` (the `SysProcAttr` line) and its imports
- Create: `internal/pkg/spawn/spawn_unix.go` (`!windows`)
- Create: `internal/pkg/spawn/spawn_windows.go` (`windows`)
- Test: existing `internal/pkg/spawn` tests stay green

**Interfaces:**
- Produces: `func detachCmd(cmd *exec.Cmd)` (package-private; sets the per-OS detach attributes). Everything else in spawn (Child/reaper/log redirect/WaitForStartup) untouched.

- [ ] **Step 1: In `spawn.go`** replace `cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}` with `detachCmd(cmd)` and drop the `syscall` import.

- [ ] **Step 2: `spawn_unix.go`**: `func detachCmd(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }` with the comment "its own session (Setsid — terminal death doesn't kill it)" carried over.

- [ ] **Step 3: `spawn_windows.go`**: `func detachCmd(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP} }` — no console at all (DETACHED), separate Ctrl-C group; stdout/stderr stay the log-file redirect from the portable body.

- [ ] **Step 4: Run** `go test ./internal/pkg/spawn/... -count=1` — PASS.

- [ ] **Step 5: Windows compile check** — `GOOS=windows go build ./internal/pkg/spawn/` — exit 0 (the `unknown field Setsid` error is gone).

- [ ] **Step 6: Commit** — `git add internal/pkg/spawn && git commit -m "ccx: spawn detaches per-OS (Setsid on unix, DETACHED_PROCESS on windows)"`

### Task 3: switcher stop ladder and pid probes go per-OS

**Files:**
- Modify: `internal/services/switcher/daemon.go` (three call sites become seam calls; `syscall`/`exec` imports drop if unused)
- Create: `internal/services/switcher/kill_unix.go` (`!windows`)
- Create: `internal/services/switcher/kill_windows.go` (`windows`)
- Test: existing `internal/services/switcher` daemon tests (the ladder pins via `SetWaitTimingsForTest`) stay green

**Interfaces:**
- Produces (all package-private): `func pidAlive(pid int) bool`; `func ownsCCX(pid int) bool`; `func hardKill(pid int)`; `func (d *HTTPDaemon) escalateStop(ctx context.Context, base string) error` — after Stop's `waitPortClosed(portWait)` fails, escalateStop returns nil when the port closed, else the exact existing final error: `the daemon is still responding (logs: <LogDir>/daemon-*.log)`.

- [ ] **Step 1: In `daemon.go`** — in `waitDrained`, replace the `_ = syscall.Kill(pid, syscall.SIGKILL)` line with `hardKill(pid)` (inside the existing `ownsCCX(pid)` guard); in `Stop`, replace the whole `for _, sig := range []syscall.Signal{…}` loop (lines 160–171) with:

```go
	return d.escalateStop(ctx, base)
```

  The comment above the loop (stale-pidfile reuse warning) moves with the unix implementation.

- [ ] **Step 2: `kill_unix.go`** — move `pidAlive`, `ownsCCX` (the `ps -o comm=` body), and add:

```go
// hardKill — SIGKILL for a daemon that overran its own drain budget.
func hardKill(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) } //nolint:gosec // our own overran daemon
```

  and the escalateStop method with the SIGTERM/SIGKILL loop moved VERBATIM from Stop (same `termWait`/`killWait` slots, same pidfile re-read + `ownsCCX` per step, same final error text).

- [ ] **Step 3: `kill_windows.go`** — windows equivalents (no console signals exist for a detached process; the graceful step already ran — Stop's POST `/admin/stop` + portWait):

```go
// pidAlive — OpenProcess probe: a live pid answers; ERROR_ACCESS_DENIED
// means it exists but is foreign/protected (the EPERM branch's twin). A
// gone pid answers ERROR_INVALID_PARAMETER.
func pidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // pid from our own pidfile
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	_ = windows.CloseHandle(h)

	return true
}
```

  `ownsCCX`: `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` → `windows.QueryFullProcessImageName` → `strings.EqualFold(filepath.Base(path), filepath.Base(os.Args[0]))` — basename granularity matching the unix `ps comm` check (a daemon from a moved copy stays stoppable). On a Query error: false. Add `hardKill` (`OpenProcess(PROCESS_TERMINATE)` → `TerminateProcess(h, 1)` → `CloseHandle`; open error = already gone, silent return) and:

```go
// escalateStop — after the graceful POST + portWait budget, a detached
// windows process receives no signals: hard kill by the (ownership-checked)
// pidfile pid, same killWait slot as the unix SIGKILL step.
func (d *HTTPDaemon) escalateStop(ctx context.Context, base string) error {
	if pid, ok := d.readPid(); ok && ownsCCX(pid) {
		hardKill(pid)
	}
	if d.waitPortClosed(ctx, base, killWait) {
		return nil
	}

	return fmt.Errorf("the daemon is still responding (logs: %s/daemon-*.log)", d.cfg.LogDir())
}
```

  (If `windows.QueryFullProcessImageName` is absent from x/sys v0.49.0, reach `kernel32.QueryFullProcessImageNameW` via `windows.NewLazySystemDLL` — same semantics.)

- [ ] **Step 4: Run** `go test ./internal/services/switcher/... -count=1` — PASS (the ladder tests pin the budget shape).

- [ ] **Step 5: Windows compile check** — `GOOS=windows go build ./internal/services/switcher/` — exit 0 (the `syscall.Kill` undefineds from the probe are gone).

- [ ] **Step 6: Commit** — `git add internal/services/switcher && git commit -m "ccx: switcher stop ladder and pid probes gain windows implementations"`

### Task 4: launch snapshot goes per-OS (linux becomes a build target)

**Files:**
- Modify: `internal/app/app.go:96-110` (the Getrlimit/Getsid block)
- Create: `internal/app/snapshot_unix.go` (`!windows`)
- Create: `internal/app/snapshot_windows.go` (`windows`)
- Test: existing `internal/app` tests stay green

**Interfaces:**
- Produces: `func snapshotKV(debug bool) []any` — the full ordered slog kv slice for the `daemon launch` line.

- [ ] **Step 1: In `app.go`** replace the rlimit/sid block with `log.Info("daemon launch", snapshotKV(opts.Debug)...)`; drop `syscall` from imports if now unused.

- [ ] **Step 2: `snapshot_unix.go`** — via `golang.org/x/sys/unix` (NOT stdlib: `syscall.Getsid` is darwin-only and this file must also compile on linux), preserving the exact darwin field order:

```go
//go:build !windows

package app

import (
	"os"

	"golang.org/x/sys/unix"
)

// snapshotKV — the forensics prefix: parent, session, fd ceiling. x/sys/unix
// so GOOS=linux compiles too (stdlib syscall.Getsid is darwin-only).
func snapshotKV(debug bool) []any {
	var nofile uint64
	var rl unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &rl); err == nil {
		nofile = rl.Cur
	}
	sid, sidErr := unix.Getsid(os.Getpid())
	if sidErr != nil {
		sid = -1
	}

	return []any{
		"pid", os.Getpid(),
		"ppid", os.Getppid(),
		"sid", sid,
		"rlimit_nofile", nofile,
		"debug", debug,
	}
}
```

- [ ] **Step 3: `snapshot_windows.go`** — `return []any{"pid", os.Getpid(), "ppid", os.Getppid(), "debug", debug}` with a comment: no Getsid/Getrlimit on windows; log what the OS answers.

- [ ] **Step 4: Run** `go test ./internal/app/... -count=1` — PASS.

- [ ] **Step 5: Linux build (first time)** — `GOOS=linux go build ./...` — exit 0. This was failing on `syscall.Getsid` (spec probe); it must now pass.

- [ ] **Step 6: Windows compile check** — `GOOS=windows go build ./internal/app/` — exit 0.

- [ ] **Step 7: Commit** — `git add internal/app && git commit -m "ccx: launch snapshot via x/sys/unix — linux builds, windows logs what it answers"`

### Task 5: jsonfile atomic rename retries through sharing violations

**Files:**
- Modify: `internal/pkg/jsonfile/jsonfile.go:65-67` (the `os.Rename` call in WriteAtomicRaw)
- Test: existing `internal/pkg/jsonfile` tests stay green (they exercise the single-attempt path)

**Interfaces:**
- Produces: nothing new (behavior only). Package vars `renameAttempts = 3` and `renameRetryPause = 100 * time.Millisecond` (vars, not consts — a future windows-side test may shorten them).

- [ ] **Step 1: Wrap the rename** in `WriteAtomicRaw`:

```go
	var err error
	for attempt := 1; ; attempt++ {
		err = os.Rename(tmpName, path)
		if err == nil {
			break
		}
		// windows: another process (AV, indexer) can hold the target open
		// for a moment — MoveFileEx then answers a sharing violation. A
		// unix rename error is real, but retrying it is harmless.
		if attempt == renameAttempts {
			break
		}
		time.Sleep(renameRetryPause)
	}
	if err != nil {
		return fmt.Errorf("jsonfile: rename %s → %s: %w", tmpName, path, err)
	}
```

- [ ] **Step 2: Run** `go test ./internal/pkg/jsonfile/... -count=1` — PASS.

- [ ] **Step 3: Windows compile check** — `GOOS=windows go build ./internal/pkg/jsonfile/` — exit 0.

- [ ] **Step 4: Commit** — `git add internal/pkg/jsonfile && git commit -m "ccx: atomic write retries the rename through windows sharing violations"`

### Task 6: browser opener and editor fallback per-OS (runtime branches)

**Files:**
- Modify: `internal/cli/command_auth.go:162-178` (openBrowser + launchOpener)
- Modify: `internal/cli/export_test.go:52` (`LaunchOpenerForTest` — signature ripple)
- Modify: `internal/cli/command_edit.go:29-31` (the `"vi"` fallback)
- Test: existing `internal/cli` tests stay green

**Interfaces:**
- Produces: `func launchOpener(argv ...string) error` (argv[0] is the program) and `func openBrowser(url string) error` — same names, new arity. No build tags: pure `exec.Command` compiles everywhere.

- [ ] **Step 1: openBrowser** becomes a runtime switch — darwin `["open", url]`, windows `["rundll32", "url.dll,FileProtocolHandler", url]` (no shell: `cmd /c start` mangles `&` in authorize URLs), default `["xdg-open", url]` — and calls `launchOpener(argv...)`. `launchOpener` reaps in the background as before (`exec.Command(argv[0], argv[1:]...)`).

- [ ] **Step 2: editor fallback** in runEdit: empty `EDITOR` → `notepad` on windows, `vi` elsewhere.

- [ ] **Step 3: Update `export_test.go`** — `var LaunchOpenerForTest = launchOpener` (no change needed if it's a plain re-assignment; fix the call sites if any test passes two args).

- [ ] **Step 4: Run** `go test ./internal/cli/... -count=1` — PASS.

- [ ] **Step 5: Windows compile check** — `GOOS=windows go build ./internal/cli/` — exit 0.

- [ ] **Step 6: Commit** — `git add internal/cli && git commit -m "ccx: browser opener and editor fallback gain windows branches"`

### Task 7: portable updater core (release fetch, verify, version compare)

**Files (one op per file, the repo convention):**
- Create: `internal/updater/updater.go` — package doc, `Service`, `NewService(hc *http.Client, base string)`, consts `defaultBase = "https://api.github.com"`, `releaseAPI = defaultBase + "/repos/ivangurin/ccx/releases/latest"`, types `Release {TagName string \`json:"tag_name"\`; Assets []Asset \`json:"assets"\`}`, `Asset {Name, BrowserDownloadURL string \`json:"…"\`}` (exact tag names: `name`, `browser_download_url`)
- Create: `internal/updater/fetch_latest.go`, `pick_asset.go`, `download.go`, `fetch_sums.go`, `verify.go`, `needs_update.go`
- Test: `internal/updater/needs_update_test.go`, `verify_test.go`, `pick_asset_test.go`, `fetch_test.go` (httptest fakes)

**Interfaces:**
- Produces (exact signatures for Task 8):
  - `func NewService(hc *http.Client, base string) *Service` — `hc` nil → `http.DefaultClient`; `base` "" → `defaultBase` (the test seam).
  - `(s *Service) FetchLatest(ctx context.Context) (Release, error)`
  - `func PickAsset(r Release, goarch string) (Asset, bool)` — matches name prefix `ccx-windows-<goarch>-`.
  - `(s *Service) Download(ctx context.Context, a Asset) ([]byte, error)`
  - `(s *Service) FetchSums(ctx context.Context, r Release) (map[string]string, error)` — reads the asset named exactly `SHA256SUMS.txt`, parses `<sha>  <filename>` lines into name→sha.
  - `func Verify(sums map[string]string, assetName string, data []byte) error` — sha256 hex match; mismatch error names both sums.
  - `func NeedsUpdate(current, latest string) bool` — strip ONE leading `v` from both; `current == "dev"` → true; equal → false; otherwise split on dots and compare fields numerically (missing field = 0); any greater field wins.

- [ ] **Step 1: Write the failing NeedsUpdate test** (`needs_update_test.go`, table-driven; the pins that matter):

```go
{"dev vs any tag", "dev", "v0.1.0", true},
{"equal", "v0.9.0", "v0.9.0", false},
{"older numeric field", "v0.9.0", "v0.10.0", true},
{"newer than latest", "v0.10.0", "v0.9.0", false},
{"patch bump", "v0.9.0", "v0.9.1", true},
```

- [ ] **Step 2: Run** `go test ./internal/updater/ -count=1` — FAIL (`undefined: NeedsUpdate`).
- [ ] **Step 3: Implement `needs_update.go`** to the signature above (numeric field compare — no semver dependency).
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Failing Verify test** (`verify_test.go`): sums from `sha256sum` of a known byte slice; good data → nil; one flipped byte → error mentioning both expected and actual sha; missing asset name in sums → error.
- [ ] **Step 6: Run** — FAIL, then implement `verify.go`, then PASS.
- [ ] **Step 7: Failing fetch tests** (`fetch_test.go`): an httptest server serving a canned releases/latest JSON and SHA256SUMS.txt and the asset bytes; `NewService(nil, ts.URL)`; assert FetchLatest parses tag_name+assets, FetchSums parses the two-line sums file, Download returns the bytes. Plus `pick_asset_test.go`: finds `ccx-windows-amd64-v0.1.2.zip`, refuses `ccx-mac-arm64-v0.1.2.zip` and a wrong-arch name.
- [ ] **Step 8: Implement** `fetch_latest.go`, `download.go`, `fetch_sums.go`, `pick_asset.go`; run all — PASS.
- [ ] **Step 9: Full suite + windows build** — `make test` (coverage gate holds — new package is well-covered), `GOOS=windows go build ./internal/updater/` — exit 0.
- [ ] **Step 10: Commit** — `git add internal/updater && git commit -m "ccx: portable updater core — release fetch, asset pick, sha verify, version compare"`

### Task 8: ccx update — portable flow, windows-only command and self-replace

**Files:**
- Create: `internal/cli/command_update.go` (portable flow)
- Create: `internal/cli/replace_windows.go` (`windows`)
- Create: `internal/cli/replace_stub.go` (`!windows`)
- Create: `internal/cli/update_cmd_windows.go` (`windows`)
- Create: `internal/cli/update_cmd_stub.go` (`!windows`)
- Modify: `internal/cli/cli.go:165-166` (registration line)
- Test: `internal/cli/command_update_test.go` (real tests, runnable on darwin)

**Interfaces:**
- Consumes: all of Task 7's `updater` signatures; `provider.NewEnv()`, `p.GetDaemon().Stop(ctx)`, and the `alive(base)` helper from `command_stop.go` for the windows tail.
- Produces: `func runUpdate(_ []string, stdout io.Writer) int` (the bodyCmd convention); `func replaceSelf(data []byte) error` (per-OS); `func newUpdateCmd(stdout io.Writer) *cobra.Command` (nil on non-windows); `func updateFlow(ctx context.Context, s *updater.Service, current string, replace func([]byte) error, stdout io.Writer) int` (the testable orchestration seam).

- [ ] **Step 1: Write the failing updateFlow tests** (`command_update_test.go`) — an httptest release server (reuse the Task 7 fake shape) + a recording replace stub:

  - success: tag newer than `v0.0.1`, sums match the served bytes → replace called once with the asset bytes, exit 0, output contains the new tag;
  - **sha mismatch: sums deliberately wrong → replace NOT called, exit 1** (Review Focus #1);
  - up-to-date: latest equals current → replace not called, exit 0, "up to date" in output;
  - dev current: `current="dev"` → proceeds to replace, exit 0 (Review Focus #2);
  - no asset for the arch (server without windows zips) → exit 1, nothing replaced.

- [ ] **Step 2: Run** `go test ./internal/cli/ -count=1 -run TestUpdateFlow` — FAIL (`undefined: updateFlow`).
- [ ] **Step 3: Implement `command_update.go`** — updateFlow in the spec's order (fetch → NeedsUpdate gate → PickAsset → Download → FetchSums → Verify → **ExtractExe → replace**, the amendment of 2026-12-03: the sums cover the ZIP asset itself, so verify the zip bytes first, then extract the root `ccx.exe` entry via `updater.ExtractExe` and hand the EXTRACTED bytes to replace) with the exact user messages: `ccx is up to date (<tag>)`; `current build is dev — installing <tag>`; `updated to <tag> — restart the daemon to pick it up` (a running daemon keeps the OLD image until restarted). `runUpdate` = `updateFlow(ctx, updater.NewService(nil, ""), Version, replaceSelf, stdout)` with a short `-run`-style comment.

- [ ] **Step 4: Run** the updateFlow tests — PASS.

- [ ] **Step 5: `replace_windows.go`** — the spec's order, with rollback:

```go
//go:build windows

package cli

// replaceSelf — swap the running binary: stop the daemon first (it runs
// this exact image), then rename-aside (succeeds even against a live
// image) and rename the new file in place. Any failure rolls the aside
// back, so the binary never ends up missing.
func replaceSelf(data []byte) error {
	base := fmt.Sprintf("http://127.0.0.1:%d", config.ResolveDaemonPort(config.NewFromEnv(), 0))
	if alive(base) {
		p, err := provider.NewEnv()
		if err != nil {
			return err
		}
		if err := p.GetDaemon().Stop(context.Background()); err != nil {
			return fmt.Errorf("update: stop the daemon first: %w", err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("update: executable: %w", err)
	}
	// temp IN the target dir (same volume — rename needs it), target perms
	tmp, err := os.CreateTemp(filepath.Dir(exe), "ccx-update-*")
	if err != nil {
		return fmt.Errorf("update: temp: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("update: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("update: close: %w", err)
	}
	old := exe + ".old"
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("update: aside: %w", err)
	}
	if err := os.Rename(tmpName, exe); err != nil {
		_ = os.Rename(old, exe) // rollback: the old binary back in place

		return fmt.Errorf("update: swap: %w", err)
	}
	_ = os.Remove(old) // best-effort; a running image may hold it
	return nil
}
```

  (`replace_stub.go`: `func replaceSelf([]byte) error { return errors.New("ccx update is windows-only") }` — unreachable, keeps compile + lets updateFlow tests run everywhere.)

- [ ] **Step 6: Registration split** — `update_cmd_windows.go`: `func newUpdateCmd(stdout io.Writer) *cobra.Command { return bodyCmd(stdout, "update", "update ccx from GitHub releases (windows)", runUpdate) }`; `update_cmd_stub.go` returns nil. In `cli.go`, append to the AddCommand block: `if u := newUpdateCmd(stdout); u != nil { root.AddCommand(u) }`. On darwin `ccx update` rides the provider-shortcut path (root forwards unknown args to `use`) and fails like any unknown provider — the owner-approved shape.

- [ ] **Step 7: Run** `go test ./internal/cli/... -count=1` — PASS; **Windows compile check** — `GOOS=windows go build ./internal/cli/` — exit 0.

- [ ] **Step 8: Full suite** — `make test` (coverage ≥80% holds).

- [ ] **Step 9: Commit** — `git add internal/cli && git commit -m "ccx: windows-only update command — self-install from GitHub releases with sha verify"`

### Task 9: release pipeline ships windows zips and SHA256SUMS

**Files:**
- Modify: `.github/workflows/release.yml` (build loop, zip step, release assets, job rename)

**Interfaces:** none in code; the asset names are a CONTRACT with Task 7/8: `ccx-windows-<arch>-<tag>.zip` (binary at root as `ccx.exe`) and `SHA256SUMS.txt` (lines `<sha256>  <filename>`).

- [ ] **Step 1: Build step** — extend the loop:

```yaml
        run: |
          for arch in arm64 amd64; do
            CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath \
              -ldflags "-X github.com/ivangurin/ccx/internal/cli.Version=${GITHUB_REF_NAME}" \
              -o "bin/ccx-$arch" ./cmd/ccx
            CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath \
              -ldflags "-X github.com/ivangurin/ccx/internal/cli.Version=${GITHUB_REF_NAME}" \
              -o "bin/ccx-windows-$arch.exe" ./cmd/ccx
          done
```

- [ ] **Step 2: Zip step** — after the two mac zips: `cp bin/ccx-windows-amd64.exe ccx.exe && zip -j "ccx-windows-amd64-${GITHUB_REF_NAME}.zip" ccx.exe` (same for arm64), then `sha256sum ccx-mac-*.zip ccx-windows-*.zip > SHA256SUMS.txt` (explicit globs — no self-inclusion).

- [ ] **Step 3: Release step** — `gh release create` gains the two windows zips and `SHA256SUMS.txt`. Rename the job `release-macos` → `release` (it is no longer mac-only). The formula step stays untouched (reads only the mac zips).

- [ ] **Step 4: Validate** — YAML parses: `ruby -ryaml -e 'YAML.load_file(".github/workflows/release.yml"); puts "ok"'`. Then review the diff against the asset-name contract above. (The workflow's first real run is the authoritative test — no dry run exists for tag-triggered releases; verify `ccx version` on the windows machine at the next tag.)

- [ ] **Step 5: Commit** — `git add .github/workflows/release.yml && git commit -m "ci: release ships windows zips and SHA256SUMS"`

### Task 10: ci.yml — push-time windows build guard

**Files:**
- Create: `.github/workflows/ci.yml`

**Interfaces:** none; constraints — `make test` depends on the `.hooks` target (activating git hooks on the runner is harmless); the windows job is build-only (see Global Constraints).

- [ ] **Step 1: Write ci.yml**:

```yaml
name: ci

on:
  push:
    branches: [main]
  pull_request:

jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
      - uses: actions/setup-go@v6
        with:
          go-version-file: go.mod
      - run: make test
  windows-build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
      - uses: actions/setup-go@v6
        with:
          go-version-file: go.mod
      - run: CGO_ENABLED=0 GOOS=windows go build ./...
```

- [ ] **Step 2: Validate YAML** (as Task 9 Step 4). Note for the first CI run: the test job's ubuntu run is the first time the suite runs on linux — if a darwin-ism surfaces, fix it then (it is a test-environment fix, not a design change).

- [ ] **Step 3: Commit** — `git add .github/workflows/ci.yml && git commit -m "ci: push-time guard — test suite and windows cross-build"`

### Task 11: README windows section, spec erratum, full matrix

**Files:**
- Modify: `README.md` (a Windows subsection under `## Install`)
- Modify: `docs/superpowers/specs/2026-12-03-windows-port-design.md` (one-line erratum)

**Interfaces:** none.

- [ ] **Step 1: README** — under `## Install`, a Windows paragraph: download `ccx-windows-<arch>-<tag>.zip` from GitHub releases, unzip, put `ccx.exe` on PATH; update with `ccx update` (self-installs the latest release; stops the daemon first); Claude Code settings live at `%USERPROFILE%\.claude\settings.json`; no WSL needed.

- [ ] **Step 2: Spec erratum** — in §7, the darwin behavior line: `ccx update` on a mac is NOT cobra's "unknown command" — root forwards unknown first args to `use` (the provider shortcut), so it fails like any unknown provider key. Fix the sentence.

- [ ] **Step 3: Full verification matrix**:
  - `make test` — PASS, coverage ≥80%;
  - `GOOS=windows go build ./...` — exit 0 (the whole spec probe list resolved: flock, Setsid, syscall.Kill all gone);
  - `GOOS=linux go build ./...` — exit 0;
  - `make lint-full` — clean;
  - `./bin/ccx version` and `./bin/ccx list` on darwin behave as before (the live daemon untouched).

- [ ] **Step 4: Commit** — `git add README.md docs/superpowers/specs/2026-12-03-windows-port-design.md && git commit -m "docs: windows install and update in README; spec erratum on darwin update-command behavior"`

### Task 12: toolchain bump to go 1.27.4 (owner request, 2026-12-03)

**Files:**
- Modify: `go.mod:3` (`go 1.27.3` → `go 1.27.4`)

**Interfaces:** none. CI and release workflows read `go-version-file: go.mod`, so they follow automatically. No `toolchain` directive exists or is needed (the local toolchain is already go1.27.4).

- [ ] **Step 1: Bump** the `go` directive in `go.mod` to `1.27.4`.

- [ ] **Step 2: Verify** — `go mod tidy` produces no diff; `make test` PASS (coverage ≥80%); `GOOS=windows go build ./...` and `GOOS=linux go build ./...` both exit 0.

- [ ] **Step 3: Commit** — `git add go.mod && git commit -m "ccx: toolchain 1.27.3 → 1.27.4"`

### Task 13: Windows install and uninstall scripts (owner request, 2026-12-03)

**Files:**
- Create: `install.ps1`, `uninstall.ps1` (repo root, next to install.sh/uninstall.sh; the mac scripts stay untouched)

**Interfaces:** none in code; the scripts speak the SAME release contract as Tasks 8/9 (`ccx-windows-<arch>-<tag>.zip`, `ccx.exe` at zip root, `SHA256SUMS.txt`). Their local gate is the ci.yml pwsh parse step (Task 10 amendment) plus the live checklist on the target machine — no PowerShell on the dev Mac by design.

- [ ] **Step 1: `install.ps1`** — params `-Tag` (default `latest`) and `-Arch` (default: `$env:PROCESSOR_ARCHITECTURE` mapped `AMD64`→`amd64`, `ARM64`→`arm64`, else hard error). Target dir `$HOME\bin` (created; idempotent — re-running updates in place). Flow: TLS 1.2 best-effort for PS 5.1 → if `$HOME\bin\ccx.exe` exists, best-effort `ccx stop` (a live daemon locks the image) → GitHub API `releases/latest` (or `releases/tags/<Tag>`; User-Agent header — the API requires one) → download `ccx-windows-<arch>-<tag>.zip` + `SHA256SUMS.txt` into a temp dir → verify the zip's `Get-FileHash` against the sums line (mismatch → fail, temp cleaned, nothing installed) → `Expand-Archive` → `ccx.exe` → `$HOME\bin\ccx.exe` → add `$HOME\bin` to the USER Path via `[Environment]::SetEnvironmentVariable(..., 'User')` when absent → print «restart your terminal, then `ccx version`».
- [ ] **Step 2: `uninstall.ps1`** — best-effort `ccx stop` → remove `$HOME\bin\ccx.exe` and `ccx.exe.old` → if `$HOME\bin` is now EMPTY, remove the dir AND strip it from the USER Path; otherwise keep it with a note → print the data note: if ccx currently manages `settings.json`, run `ccx restore` first; `%USERPROFILE%\.ccx` is kept and must be deleted manually.
- [ ] **Step 3: Validate** — no local pwsh: the gate is Task 10's ci.yml parse step + careful self-review; cross-check every URL/asset name against the Task 9 workflow's exact strings.
- [ ] **Step 4: Commit** — `git add install.ps1 uninstall.ps1 && git commit -m "ci: windows install and uninstall PowerShell scripts"`

### Task 14: windows console prep (peer review, 2026-12-03)

**Files:**
- Create: `internal/pkg/console/console.go` (portable no-op `Prepare()`, doc comment), `internal/pkg/console/console_windows.go` (the real one)
- Modify: the two render entry points — the menu (`internal/cli` menu → `tui.SelectStaged` call site) and the tester's render path — to call `console.Prepare()` once before the first frame.

**Why:** `x/term.MakeRaw` on windows enables VT INPUT only; `ENABLE_VIRTUAL_TERMINAL_PROCESSING` on the output handle is set by nobody, and classic conhost defaults it OFF — the TUI/tester repaint sequences (`\x1b[%dA\x1b[J`) would print raw. MakeRaw SUCCEEDS, so the numbered fallback never triggers — the spec §6 premise was incomplete (peer-review finding). Non-ASCII glyphs (—, ·, ★, ✓) additionally garble under CP866 without `SetConsoleOutputCP(CP_UTF8)`.

- [ ] **Step 1: `console_windows.go`** — `Prepare()`: get the stdout `windows.Handle`, `SetConsoleMode` adding `ENABLE_VIRTUAL_TERMINAL_PROCESSING` (keep existing mode bits — read-modify-write), then `SetConsoleOutputCP(65001)` (CP_UTF8; x/sys doesn't export it — a local const; the plan's original 11001 was a controller error, corrected 2026-12-03 after the implementer caught it); both best-effort (errors ignored — Windows Terminal/ConPTY already has VT on, and a failure must not break the run). `console.go`: portable `Prepare()` empty no-op + the why-comment.
- [ ] **Step 2: call sites** — one `console.Prepare()` call before the first render in the menu path and the tester render path (not per-frame).
- [ ] **Step 3: Verify** — `make test` green; `GOOS=windows go build ./...` exit 0; the portable no-op must not change darwin output.
- [ ] **Step 4: Commit** — `git add internal/pkg/console internal/cli internal/services/tester && git commit -m "ccx: windows console prep — VT output mode and UTF-8 codepage before renders"`

### Task 15: lint-full gate — split writeSettings (owner request, 2026-12-03)

**Files:**
- Modify: `internal/services/switcher/write_settings.go` (pure extraction; the file's other helpers stay)

**Why:** `make lint-full` fails pre-existing on main — gocognit 18>15 in `(*Service).writeSettings`. The owner ruled: fix it now, on this branch. The fix is a pure extraction with byte-identical behavior; the existing switcher suite pins every invariant (managed keys, always-env add-if-missing, modelless pins, adviser alias, golden formatting).

- [ ] **Step 1: Extract two helpers in the same file (private helpers ride with their consumer):**
  - `prepareEnv(env, currentEnv map[string]string, profile *models.Profile)` — the providerEnvFlags call plus the always-env add-if-missing loop, comments carried verbatim.
  - `applyModelFacts(settings *models.Settings, model string, profile *models.Profile) error` — the model-pin pair (ClearModelPins/SetModelPin) + SetModelSettings + the advisorModel conditional, comments carried verbatim.
  - `writeSettings` keeps: load → backup → providerEnvFlags-in-prepareEnv + stale → PatchEnv → applyModelFacts → PrettyPrint → WriteAtomicRaw.
- [ ] **Step 2: Verify** — `golangci-lint run internal/services/switcher/...` (gocognit green); `go test ./internal/services/switcher/... -count=1` PASS untouched; `make test` once (≥80%); `make lint-full` exit 0.
- [ ] **Step 3: Commit** — `git add internal/services/switcher/write_settings.go && git commit -m "ccx: split writeSettings — lint-full green (gocognit)"`

### Task 10 amendment (same day): ci.yml syntax-gates the PowerShell scripts

The `windows-build` job gains a step AFTER the go build:

```yaml
      - name: Syntax-check PowerShell scripts
        shell: pwsh
        run: |
          foreach ($f in @('install.ps1', 'uninstall.ps1')) {
            $errs = $null
            [System.Management.Automation.Language.Parser]::ParseFile((Resolve-Path $f).Path, [ref]$null, [ref]$errs) | Out-Null
            if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Error $_.Message }; exit 1 }
          }
```

(GitHub ubuntu runners carry pwsh preinstalled; `shell: pwsh` works without any runner change. This task's own brief below stays; implement the parse step as part of ci.yml.)

**Second amendment (peer review, 2026-12-03): vet gate + test-file tag.** The windows code currently gets no vet (it was dropped over one test file). Task 10 additionally: (a) add `//go:build !windows` to `internal/app/app_signals_test.go` (it pins unix signals via stdlib `syscall` — unix-legit, windows-irrelevant); (b) change the ci.yml windows job to `GOOS=windows go build ./...` AND `GOOS=windows go vet ./...`.

### Task 11 amendment: README windows subsection leads with the one-liners

`powershell -c "irm https://raw.githubusercontent.com/ivangurin/ccx/main/install.ps1 | iex"` for install and the uninstall twin, manual zip download kept as the fallback path, `ccx update` named as the everyday updater.

## Live checklist (after merge, on the windows machine — from the spec)

`ccx init` → `ccx use` direct anthropic → `ccx use` a translated provider (daemon spawns, `/health` answers, settings written) → mid-session switch back → `ccx auth codex` (browser + callback) → menu TUI arrows/filter → `ccx stop` (graceful via `/admin/stop`) → foreign-daemon refusal probe → `ccx update` end-to-end (second run: "up to date") → two parallel `ccx use` (LockFileEx contention shows the normal busy error) → a daemon from a moved ccx.exe copy is still stoppable (rename a running ccx.exe and query the image path — ownsCCX must still answer) → stop/restart invoked as BARE `ccx` from cmd.exe — a REGRESSION CHECK: eadeae4 made the windows pid probes extension-tolerant (argv[0] without `.exe` used to make ownsCCX refuse; the cause is fixed, the probe stays to catch a relapse) → `install.ps1` clean-machine run (PATH entry appears, `ccx version` answers) → `install.ps1` re-run (idempotent update in place) → `uninstall.ps1` (exe gone, PATH entry stripped on an emptied dir; data note printed) → PATH %VAR% preservation (nit-fix wave 2026-12-04): with a user Path carrying %VAR% entries (REG_EXPAND_SZ, e.g. `%JAVA_HOME%\bin`), run `install.ps1` and then `uninstall.ps1` on an emptied dir — the raw %VAR% text and the ExpandString kind must survive BOTH writes, and the uninstall's strip must remove an expandable `%USERPROFILE%\bin` entry too (both scripts read the value raw and write kind-preserving now; the old .NET read/write pair flattened on the first rewrite).

Peer-review probes (2026-12-03, each answers "does it work / does the error tell the truth"): the SAME switch invoked from cmd.exe, PowerShell, and Git Bash (argv[0] shapes differ); menu/tester rendering in CLASSIC conhost vs Windows Terminal (Task 14's VT prep should make both clean); `ccx list`/`status`/`help` GLYPH RENDERING in both conhost and Windows Terminal on the machine's default codepage (the global console prep of 2026-12-04 must make the everyday commands clean too, not just the render paths); daemon SURVIVES closing the terminal it was spawned from (DETACHED_PROCESS must match the Setsid promise); `netsh interface ipv4 show excludedportrange protocol=tcp` — Hyper-V/WSL2 reserve ranges that make binds fail with WSAEACCES (if 4567/1455/1457 fall inside, the codex login error text "ports busy" lies — check the reservation before blaming ccx); corporate proxy: Go reads proxy ONLY from env — set HTTP_PROXY/HTTPS_PROXY user env if the machine needs one (the spec's "no restrictions" does not cover this); `ccx update` with corporate real-time AV ENABLED — watch for a sharing violation on the swap (the rename retry must absorb short holds); a SECOND consecutive `ccx update` — the stale .old pre-clean path; `ccx update` with a long SSE stream in flight — the daemon stop drains it and the swap happens after (drain behavior).

Task 16 additions (2026-12-04, glm-5.4 second opinion): `ccx use` DURING an active long SSE stream — the switcher's own drain/lock race (the update-with-stream probe above covers the updater's stop; the plain switch needs its own); the daemon survives being spawned from a VS Code terminal and from Claude Code's `!`-shell — the job-object kill-on-close nuance one layer past the terminal-close probe above (DETACHED_PROCESS does not break away from a job: a parent that closes by killing its job takes the daemon with it, and both of those parents are job-prone); Windows Defender/AV QUARANTINE HISTORY checked after the FIRST `ccx update` (unknown-hash behavioral detection can quarantine the just-swapped image even though the checksum verified — the rename retry absorbs holds, not removals); proxy env INHERITANCE — HTTP(S)_PROXY set as USER env visible to the daemon spawned from different shells (each shell passes the snapshot it started with — spawn the daemon fresh from each shell after the var is set).
