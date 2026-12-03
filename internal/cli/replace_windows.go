//go:build windows

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/provider"
)

// replaceSelf — swap the running binary: stop the daemon first (it runs
// this exact image), then rename-aside (succeeds even against a live
// image) and rename the new file in place. Any failure rolls the aside
// back, so the binary never ends up missing. The daemon probe is runStop's
// shape (provider → ResolveDaemonPort → alive → Stop): one implementation
// of the port resolution and the shutdown ladder.
func replaceSelf(data []byte) error {
	p, err := provider.NewEnv()
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", config.ResolveDaemonPort(p.GetConfig(), 0))
	if alive(base) {
		if err := p.GetDaemon().Stop(context.Background()); err != nil {
			return fmt.Errorf("update: stop the daemon first: %w", err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("update: executable: %w", err)
	}
	// temp IN the target dir: the swap is a rename, and a rename needs the
	// same volume (windows has no rename-across-volumes)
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
