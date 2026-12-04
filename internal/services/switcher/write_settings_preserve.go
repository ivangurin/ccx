package switcher

import (
	"fmt"

	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

// writeSettingsPreserve — the key-swap write: backup → surgical env patch
// limited to `changes` (replaced in place / appended) and `removals`
// (deleted) → pretty-print. Deliberately NOT the full writeSettings
// pipeline: no stale sweep, no provider flags, no always-env, no model
// facts — the preserve contract is that nothing but the credential keys
// moves. Everything else (key order, user blocks, whitespace policy via the
// trailing PrettyPrint) follows the same rules as writeSettings.
func (s *Service) writeSettingsPreserve(changes map[string]string, removals []string) error {
	settings, err := models.LoadSettings(s.cfg.SettingsPath())
	if err != nil {
		return fmt.Errorf("ccx: no %s — it is created by the first run of Claude Code", s.cfg.SettingsPath())
	}

	if err := backupSettings(s.cfg, settings); err != nil {
		return err
	}
	if err := settings.PatchEnv(removals, changes); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := settings.PrettyPrint(); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := jsonfile.WriteAtomicRaw(s.cfg.SettingsPath(), settings.Bytes(), 0o600); err != nil {
		return fmt.Errorf("ccx: writing settings.json: %w", err)
	}

	return nil
}
