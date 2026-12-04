package switcher

import (
	"context"
	"fmt"

	"github.com/ivangurin/ccx/internal/models"
)

// applyDirect — a direct anthropic profile: upstream URL + credential into
// settings.json, then a best-effort stop of the daemon (it is not needed
// anymore; a failure to stop must not fail the already-committed switch).
// preserve: a pure key swap between two modelless anthropic providers —
// only the credential keys move (applyDirectPreserve), nothing else in the
// file changes.
func (s *Service) applyDirect(
	ctx context.Context,
	profile *models.Profile,
	profileKey string,
	model *models.Model,
	preserve bool,
) (string, error) {
	if profile.BaseURL == "" {
		return "", fmt.Errorf(
			"ccx: provider %s has no base_url — add it to providers.json"+
				" — settings.json untouched, you stay on the previous provider", profile.Name,
		)
	}
	if preserve {
		return s.applyDirectPreserve(ctx, profile, profileKey)
	}

	env := directEnv(profile, model)

	mid := modelID(model)
	if err := s.writeSettings(env, mid, profile); err != nil {
		return "", err
	}
	if err := s.writeState(profileKey, mid); err != nil {
		return "", err
	}

	out := fmt.Sprintf("Switched: %s · %s (direct)", profile.Name, profile.BaseURL)
	if model != nil {
		out = fmt.Sprintf("Switched: %s · model %s · %s (direct)", profile.Name, model.ID, profile.BaseURL)
	}
	if err := s.daemon.Stop(ctx); err != nil {
		out += fmt.Sprintf("\nnote: the daemon is still running: %v (ccx stop)", err)
	}

	return out, nil
}

// directEnv — the env block for a direct anthropic profile: the upstream
// URL, its credential (auth_token — the only credential field; an empty one
// writes no credential var — Claude Code authenticates with its own
// account) and the model pinning (nil model — modelless: no pins). The
// base_url check lives in applyDirect, ahead of the preserve branch.
func directEnv(profile *models.Profile, model *models.Model) map[string]string {
	env := map[string]string{}
	env[baseURLEnvKey] = profile.BaseURL
	if profile.AuthToken != "" {
		env[credentialEnvKey] = profile.AuthToken
	}
	pinModel(env, profile, model)

	return env
}
