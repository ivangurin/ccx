package switcher

import (
	"context"
	"fmt"

	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

const (
	baseURLEnvKey    = "ANTHROPIC_BASE_URL"
	credentialEnvKey = "ANTHROPIC_AUTH_TOKEN" //nolint:gosec // the env VAR NAME, not a credential
)

// keySwapPreserve — whether this switch is a pure anthropic key swap: the
// target AND the recorded current provider (state.json, resolved in the same
// providers.json snapshot the switch loaded) are both protocol-anthropic
// providers with no models. The owner keeps several Anthropic keys as
// several such providers; hitting one key's rate limit moves to the next —
// a credential exchange that must not act like a model decision
// (docs/superpowers/specs/2026-12-04-anthropic-key-swap-preserve-design.md).
// Any miss — absent/corrupt state, unknown, translated or gained-models
// current — is a normal full apply: foreign pins must die (the 2026-12-03
// modelless invariant stays in force everywhere else).
func (s *Service) keySwapPreserve(providers *models.Providers, next *models.Profile) bool {
	if next.Protocol != models.ProtocolAnthropic || len(next.Models) != 0 {
		return false
	}
	var state models.State
	if err := jsonfile.ReadJSON(s.cfg.StatePath(), &state); err != nil || state.Provider == "" {
		return false
	}
	cur := providers.Providers.Get(state.Provider)

	return cur != nil && cur.Protocol == models.ProtocolAnthropic && len(cur.Models) == 0
}

// applyDirectPreserve — the credential exchange: exactly the two keys move
// (PatchEnv replaces them in place; nothing else in the file is touched —
// no stale sweep, no provider flags, no always-env, no model facts); a
// token-less target still REMOVES the previous token (keeping it would keep
// serving the rate-limited key). Backup-once, pretty-print and the atomic
// write ride the same helpers as the full path. Committed, the daemon is
// stopped best-effort like any direct switch.
func (s *Service) applyDirectPreserve(
	ctx context.Context,
	profile *models.Profile,
	profileKey string,
) (string, error) {
	changes := map[string]string{baseURLEnvKey: profile.BaseURL}
	var removals []string
	if profile.AuthToken == "" {
		removals = append(removals, credentialEnvKey)
	} else {
		changes[credentialEnvKey] = profile.AuthToken
	}
	if err := s.writeSettingsPreserve(changes, removals); err != nil {
		return "", err
	}
	if err := s.writeState(profileKey, ""); err != nil {
		return "", err
	}

	out := fmt.Sprintf("Switched: %s · %s (direct)", profile.Name, profile.BaseURL)
	if err := s.daemon.Stop(ctx); err != nil {
		out += fmt.Sprintf("\nnote: the daemon is still running: %v (ccx stop)", err)
	}

	return out, nil
}
