//go:build windows

package console

import (
	"sync"

	"golang.org/x/sys/windows"
)

// cpUTF8 — winnls.h CP_UTF8; x/sys/windows does not export it. Not the OEM
// codepage a console boots with (CP866 on a Russian locale) — that is the
// one garbling the glyphs.
const cpUTF8 = 65001

// Saved console state for Restore. Prepare runs once per process
// (cli.Execute); a second call must not re-save the already-switched
// codepages as "original", hence the Once.
var (
	prepareOnce    sync.Once
	savedOutputCP  uint32
	savedInputCP   uint32
	haveOutputCP   bool
	haveInputCP    bool
	restorePending bool
)

// Prepare — make the console interpret what ccx writes: VT output
// processing on stdout (read-modify-write, every existing mode bit kept),
// the UTF-8 output codepage, and the UTF-8 input codepage (the menu's
// cooked fallback reader decodes typed bytes with it). The codepage values
// are saved for Restore — ccx borrows the user's console and must give it
// back as found. All best-effort, errors deliberately ignored: a redirected
// stdout is not a console (GetConsoleMode fails — nothing to prepare, the
// pipe carries UTF-8 untouched), Windows Terminal and ConPTY already run VT
// on, and a console quirk must never abort a run.
func Prepare() {
	prepareOnce.Do(func() {
		h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
		if err != nil {
			return
		}
		var mode uint32
		if err := windows.GetConsoleMode(h, &mode); err != nil {
			return // stdout is a pipe/file, not a console — nothing to prepare
		}
		if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
			_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
		}

		if cp, err := windows.GetConsoleOutputCP(); err == nil {
			savedOutputCP, haveOutputCP = cp, true
		}
		if cp, err := windows.GetConsoleCP(); err == nil {
			savedInputCP, haveInputCP = cp, true
		}
		_ = windows.SetConsoleOutputCP(cpUTF8)
		_ = windows.SetConsoleCP(cpUTF8)
		restorePending = true
	})
}

// Restore — undo Prepare's codepage flips on process exit (best-effort; the
// VT output bit stays enabled — leaving it on is what every modern windows
// console wants anyway). A no-op when Prepare never reached the console
// (pipes, the detached daemon's log-file stdout).
func Restore() {
	if !restorePending {
		return
	}
	if haveOutputCP {
		_ = windows.SetConsoleOutputCP(savedOutputCP)
	}
	if haveInputCP {
		_ = windows.SetConsoleCP(savedInputCP)
	}
	haveOutputCP, haveInputCP, restorePending = false, false, false
}
