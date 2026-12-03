//go:build !windows

package cli

import "errors"

// replaceSelf — the non-windows stub: ccx update is windows-only (the
// command is not even registered here), so the real swap never runs. The
// stub keeps the portable flow compilable and testable on every OS.
func replaceSelf([]byte) error {
	return errors.New("ccx update is windows-only")
}
