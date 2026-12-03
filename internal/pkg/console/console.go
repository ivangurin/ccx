//go:build !windows

// Package console prepares the process terminal for ANSI rendering on the
// one platform whose consoles need an explicit opt-in — windows (the real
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
// degraded menu. On top of that, the OEM output codepage (CP866 on a
// Russian locale) garbles the non-ASCII glyphs (—, ·, ★, ✓) the renders
// carry.
//
// The render entry points — the cli menu (before tui.SelectStaged) and the
// tester renderer (its constructor) — call Prepare once, before the first
// frame; never per frame.
package console

// Prepare — terminal preparation for ANSI + UTF-8 rendering. POSIX
// terminals interpret escape sequences and UTF-8 unconditionally, so this
// is an empty no-op; the windows build carries the real one.
func Prepare() {}
