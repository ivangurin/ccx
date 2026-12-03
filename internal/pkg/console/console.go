//go:build !windows

// Package console prepares the process terminal for ANSI + UTF-8 rendering on
// the one platform whose consoles need an explicit opt-in — windows (the real
// implementation is console_windows.go; this file is what every other
// platform builds).
//
// Why it exists (peer-review finding, 2026-12-03): x/term.MakeRaw on
// windows drives the INPUT handle only — it enables VT input so arrow keys
// arrive as escape sequences, but nobody sets ENABLE_VIRTUAL_TERMINAL_
// PROCESSING on the OUTPUT handle, and classic conhost defaults that bit
// OFF — the in-place repaint sequences the tui and the tester write
// (\r\x1b[<n>A\x1b[J) would print as raw characters. MakeRaw SUCCEEDS, so
// the numbered fallback never triggers: the user sees garbage frames, not a
// degraded menu.
//
// The scope is GLOBAL with an undo (final-review ruling, 2026-12-04):
// non-ASCII glyphs (—, ·, →, ★, ⚠) sit in everyday output — ccx
// list/status/help/update, not just the render paths — and both conhost
// AND ConPTY (Windows Terminal) decode console output with the console's
// OEM codepage by default (CP866 on a Russian locale, CP437 on en-US), so
// day-one output was mojibake almost everywhere under the old
// render-paths-only scoping. cli.Execute calls Prepare once for EVERY
// command and defers Restore on every exit path; Restore puts the
// codepages back so the shell that inherits the console after us decodes
// its own output the way it expects.
package console

// Prepare — terminal preparation for ANSI + UTF-8 rendering: VT output mode
// and the UTF-8 codepages (output, plus input for the menu's cooked fallback
// reader). POSIX terminals interpret escape sequences and UTF-8
// unconditionally, so this is an empty no-op; the windows build carries the
// real one.
func Prepare() {}

// Restore — undo Prepare on exit (the codepage flips; the VT bit stays on).
// A no-op here (Prepare never did anything); the windows build restores the
// saved codepages.
func Restore() {}
