package switcher

import (
	"maps"
	"strconv"

	"github.com/ivangurin/ccx/internal/models"
)

// pinnedKeys — the env vars pinning the SELECTED model. ANTHROPIC_DEFAULT_
// MODEL is written separately (defaultModelPin): it follows the provider's
// default-flagged model, not the selection. The rest of the
// ANTHROPIC_DEFAULT_*_MODEL family is CONFIG-driven role pins (rolePins
// below) — explicit flags on model entries; the historical DERIVED
// multi-mapping (computed from the selection, plus the deprecated
// ANTHROPIC_SMALL_FAST_MODEL) stays unwritten and a leftover dies on the
// next switch via the ANTHROPIC_* stale sweep in writeSettings.
var pinnedKeys = []string{
	"ANTHROPIC_MODEL",
}

// defaultModelPin writes ANTHROPIC_DEFAULT_MODEL — Claude Code's default of
// new sessions and its /model picker's Default row (verified via docs fetch:
// that row resolves the account RUNTIME default — the settings model key and
// ANTHROPIC_MODEL do NOT feed it — and this variable redirects it): the
// provider's default-flagged model when it has one, the selected model
// otherwise.
func defaultModelPin(env map[string]string, profile *models.Profile, model *models.Model) {
	defaultID, ok := profile.DefaultModel()
	if !ok {
		defaultID = model.ID
	}
	env["ANTHROPIC_DEFAULT_MODEL"] = defaultID
}

// rolePins scans the profile's whole model list and maps each
// ANTHROPIC_DEFAULT_*_MODEL role (the Claude Code family: haiku — background
// traffic, sonnet/opus/fable — model aliases) to the id of the FIRST model
// in list order carrying the flag. Roles with no flagged model are absent
// from the result (no var written; a stale one is wiped as ANTHROPIC_*).
func rolePins(profile *models.Profile) map[string]string {
	roles := map[string]string{}
	for i := range profile.Models {
		m := &profile.Models[i]
		for _, role := range []struct {
			key string
			on  bool
		}{
			{"ANTHROPIC_DEFAULT_HAIKU_MODEL", m.Haiku},
			{"ANTHROPIC_DEFAULT_SONNET_MODEL", m.Sonnet},
			{"ANTHROPIC_DEFAULT_OPUS_MODEL", m.Opus},
			{"ANTHROPIC_DEFAULT_FABLE_MODEL", m.Fable},
		} {
			if role.on {
				if _, ok := roles[role.key]; !ok {
					roles[role.key] = m.ID
				}
			}
		}
	}

	return roles
}

// subagentKey — CLAUDE_CODE_SUBAGENT_MODEL, the subagent-model pin driven by
// the per-model subagent flag: written only when a model carries it, wiped
// otherwise (ccx-owned — a manual value or a leftover from another provider
// dies).
var subagentKey = "CLAUDE_CODE_SUBAGENT_MODEL"

// subagentModel — the id of the FIRST model in list order carrying the
// subagent flag (verbatim, the [1m] suffix stays — same as the role pins);
// "" when no model does.
func subagentModel(profile *models.Profile) string {
	for i := range profile.Models {
		if profile.Models[i].Subagent {
			return profile.Models[i].ID
		}
	}

	return ""
}

// advisorToolKey — CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL, the gate for
// Claude Code's experimental advisor tool, driven by the per-model adviser
// flag: ANY adviser-flagged model in the list turns it on (even one with no
// role flag — the env gates the FEATURE, advisorModel pins the ALIAS); no
// adviser model → the var is wiped (ccx-owned).
var advisorToolKey = "CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL"

// hasAdviserModel — whether ANY model in the list carries the adviser flag.
func hasAdviserModel(profile *models.Profile) bool {
	for i := range profile.Models {
		if profile.Models[i].Adviser {
			return true
		}
	}

	return false
}

// pinModel writes the model pin; a model with max_context_tokens additionally
// caps the window Claude Code believes it has: the 1M context is disabled,
// the window pinned, the auto-compact threshold set 10% below the cap (room
// to compact BEFORE the hard limit). Role flags anywhere in the profile pin
// the ANTHROPIC_DEFAULT_*_MODEL family to the flagged models' ids (rolePins);
// the subagent flag anywhere in the profile pins CLAUDE_CODE_SUBAGENT_MODEL
// to the first flagged model's id (subagentModel); ANY adviser-flagged model
// turns the experimental advisor tool env on (advisorToolKey). Unset facts ⇒
// the corresponding keys are not written;
// writeSettings wipes any stale copy (the keys are ccx-owned). The per-model
// effort does NOT ride env: it lands in modelSettings.<id>.effortLevel
// (writeSettings → SetModelSettings); the adviser flag ALSO lands in the
// advisorModel settings key when its model carries a role flag.
func pinModel(env map[string]string, profile *models.Profile, model *models.Model) {
	if model == nil {
		return // a modelless provider pins nothing — Claude Code keeps its defaults
	}
	for _, key := range pinnedKeys {
		env[key] = model.ID
	}
	defaultModelPin(env, profile, model)
	maps.Copy(env, rolePins(profile))
	if sub := subagentModel(profile); sub != "" {
		env[subagentKey] = sub
	}
	if hasAdviserModel(profile) {
		env[advisorToolKey] = "1"
	}
	if model.MaxContextTokens > 0 {
		window := model.MaxContextTokens
		env["CLAUDE_CODE_DISABLE_1M_CONTEXT"] = "1"
		env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] = strconv.Itoa(window)
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = strconv.Itoa(window - window/10)
	}
}
