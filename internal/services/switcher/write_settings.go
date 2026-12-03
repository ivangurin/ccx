package switcher

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
)

// writeSettings: backup → surgical env patch (managed keys) → model pinning
// → the per-model effort map (modelSettings) → advisorModel → pretty-print.
// env is the fresh block content (daemonEnv or directEnv); model is the
// selected model's id — "" for a modelless provider (the pin pair is
// cleared instead of pinned); profile supplies the FULL model id list
// (availableModels), the effort entries, the provider flag vars and the
// adviser alias. The patcher edits the file's own text, so
// everything outside env/the pin/modelSettings/advisorModel — key order,
// user blocks — survives untouched; the formatting itself is normalized by
// the trailing PrettyPrint (2-space indent, one trailing newline — the
// owner-decided policy that superseded byte-for-byte whitespace).
func (s *Service) writeSettings(env map[string]string, model string, profile *models.Profile) error {
	settings, err := models.LoadSettings(s.cfg.SettingsPath())
	if err != nil {
		return fmt.Errorf("ccx: no %s — it is created by the first run of Claude Code", s.cfg.SettingsPath())
	}

	if err := backupSettings(s.cfg, settings); err != nil {
		return err
	}

	currentEnv := settings.Env()
	prepareEnv(env, currentEnv, profile)
	stale := staleEnvKeys(currentEnv, env)

	if err := settings.PatchEnv(stale, env); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := applyModelFacts(settings, model, profile); err != nil {
		return err
	}
	// the formatting policy (owner decision 2026-11-28): every switch leaves
	// the file pretty-printed — 2-space indent, one trailing newline; the
	// patcher's output is normalized whole (content and key order survive)
	if err := settings.PrettyPrint(); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	// WriteAtomicRaw (not a local copy): settings.json is patched as TEXT and
	// the shared helper's perm policy keeps the file's existing perms — the
	// file belongs to Claude Code, not to ccx, and a switch must not
	// silently tighten it.
	if err := jsonfile.WriteAtomicRaw(s.cfg.SettingsPath(), settings.Bytes(), 0o600); err != nil {
		return fmt.Errorf("ccx: writing settings.json: %w", err)
	}

	return nil
}

// prepareEnv completes the fresh env block in place: the provider-level
// flag vars, then the always-env defaults (currentEnv is the settings
// file's own env block — the add-if-missing baseline). The caller
// computes the stale list after this returns; that is equivalent to the
// pre-split order (stale sat between the two steps) because an always-env
// key is never stale-listed — see the loop.
func prepareEnv(env, currentEnv map[string]string, profile *models.Profile) {
	providerEnvFlags(env, profile)

	// always-env: present in every block ccx writes, but added ONLY when the
	// final env would lack the key — a value already in the file (the user's
	// own) wins and is never overwritten. staleEnvKeys never lists an
	// always-env key (they are neither managed nor ANTHROPIC_*), so a stale
	// wipe can never mask a default here.
	for k, v := range alwaysEnv {
		if _, ok := env[k]; ok {
			continue
		}
		if _, ok := currentEnv[k]; ok {
			continue
		}
		env[k] = v
	}
}

// applyModelFacts writes the model-shaped keys onto settings: the pin pair
// (cleared wholesale for a modelless provider), the per-model effort map
// (modelSettings) and the adviser alias.
func applyModelFacts(settings *models.Settings, model string, profile *models.Profile) error {
	if model == "" {
		// a modelless provider: the pin pair is DELETED (ccx-owned wholesale)
		// — a leftover would pin foreign models onto the default lineup
		if err := settings.ClearModelPins(); err != nil {
			return fmt.Errorf("ccx: %w", err)
		}
	} else if err := settings.SetModelPin(model, profile.ModelIDs()); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if err := settings.SetModelSettings(modelSettingsFor(profile)); err != nil {
		return fmt.Errorf("ccx: %w", err)
	}
	if alias, ok := advisorModelFor(profile); ok {
		if err := settings.SetAdvisorModel(alias); err != nil {
			return fmt.Errorf("ccx: %w", err)
		}
	}

	return nil
}

// alwaysEnv — the flag ccx guarantees on every switch: the auto-mode server
// off. Add-if-missing only (see writeSettings): ccx never overwrites a value
// it does not own. The traffic/teams pair moved OUT of here onto the
// provider (disable_nonessential_traffic / experimental_agent_teams —
// providerEnvFlags): they are provider facts now, not global guarantees.
var alwaysEnv = map[string]string{
	"CLAUDE_CODE_AUTO_MODE_SERVER": "0",
}

// providerFlagKeys — the env vars driven by provider-level bool fields
// (disable_nonessential_traffic, experimental_agent_teams): a true field
// pins the var to "1", false/absent keeps it out of the fresh block — the
// keys are ccx-owned, so a manual value or a leftover from the old
// always-env pair dies on the next switch (staleEnvKeys).
var providerFlagKeys = []string{
	"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC",
	"CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS",
}

// providerEnvFlags adds the provider-level flag vars: a true field pins its
// var to "1" (an existing value is overwritten in place — the key is
// ccx-owned); false/absent writes nothing, and the managed wipe removes
// whatever is in the file.
func providerEnvFlags(env map[string]string, profile *models.Profile) {
	if profile.DisableNonessentialTraffic {
		env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
	}
	if profile.ExperimentalAgentTeams {
		env["CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS"] = "1"
	}
}

// advisorModelFor — the provider's advisor alias: the FIRST model carrying
// adviser decides, its role flags checked in the order fable → opus →
// sonnet → haiku. ok=false when no model qualifies (an adviser model with
// no role flag included) — the caller then leaves the existing
// advisorModel key untouched (the key is NOT ccx-owned).
func advisorModelFor(profile *models.Profile) (string, bool) {
	for i := range profile.Models {
		m := &profile.Models[i]
		if !m.Adviser {
			continue
		}
		switch {
		case m.Fable:
			return "fable", true
		case m.Opus:
			return "opus", true
		case m.Sonnet:
			return "sonnet", true
		case m.Haiku:
			return "haiku", true
		}
	}

	return "", false
}

// contextKeys — the CLAUDE_CODE_* trio derived from max_context_tokens:
// written only for a capped model, wiped otherwise (a manual value dies too —
// the window cap is a per-model fact, not a user preference).
var contextKeys = []string{
	"CLAUDE_CODE_DISABLE_1M_CONTEXT",
	"CLAUDE_CODE_MAX_CONTEXT_TOKENS",
	"CLAUDE_CODE_AUTO_COMPACT_WINDOW",
}

// effortKey — CLAUDE_CODE_EFFORT_LEVEL, the legacy carrier of the per-model
// effort: no longer written (the level now lives in
// modelSettings.<id>.effortLevel), kept managed so a leftover from an older
// ccx dies on the first switch.
var effortKey = "CLAUDE_CODE_EFFORT_LEVEL"

// modelSettingsFor — the provider's per-model effort entries: every model
// carrying effort under its bare id, selected or not — the level follows the
// model through mid-session /model switches, which the single env var could
// never do.
func modelSettingsFor(profile *models.Profile) map[string]string {
	entries := map[string]string{}
	for i := range profile.Models {
		m := &profile.Models[i]
		if m.Effort != "" {
			entries[bareModelID(m.ID)] = m.Effort
		}
	}

	return entries
}

// bareModelID cuts a trailing "[…]" bracket suffix (Claude Code's 1M-context
// marker): modelSettings is keyed by the canonical bare id, the suffixed
// session ids match onto the same entry (docs).
func bareModelID(id string) string {
	if i := strings.IndexByte(id, '['); i > 0 {
		return id[:i]
	}

	return id
}

// staleEnvKeys — the keys to wipe: the managed (ccx-owned) context trio and
// effort key plus every ANTHROPIC_* key that is present now but absent from
// the fresh block; all ANTHROPIC_* are wiped, not only managed ones (past
// profile keys and manual values must not survive a switch — parity with
// bash with_entries). Profile env keys are gone — a user key is simply never
// touched.
func staleEnvKeys(current, fresh map[string]string) []string {
	managed := map[string]bool{}
	for _, k := range contextKeys {
		managed[k] = true
	}
	managed[effortKey] = true
	managed[subagentKey] = true
	managed[advisorToolKey] = true
	for _, k := range providerFlagKeys {
		managed[k] = true
	}

	var stale []string
	for k := range current {
		if _, keep := fresh[k]; keep {
			continue
		}
		if managed[k] || strings.HasPrefix(k, "ANTHROPIC_") {
			stale = append(stale, k)
		}
	}
	slices.Sort(stale)

	return stale
}
