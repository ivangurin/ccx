//go:build windows

package console

import (
	"golang.org/x/sys/windows"
)

// cpUTF8 — winnls.h CP_UTF8; x/sys/windows does not export it. Not the OEM
// codepage a console boots with (CP866 on a Russian locale) — that is the
// one garbling the glyphs.
const cpUTF8 = 65001

// Prepare — make the console interpret what ccx writes: VT output
// processing on stdout (read-modify-write, every existing mode bit kept)
// and the UTF-8 output codepage. All best-effort, errors deliberately
// ignored: a redirected stdout is not a console (GetConsoleMode fails —
// nothing to prepare), Windows Terminal and ConPTY already run VT on, and
// a console quirk must never abort a run.
func Prepare() {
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

	_ = windows.SetConsoleOutputCP(cpUTF8)
}
