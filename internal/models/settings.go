package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/ivangurin/ccx/internal/pkg/jsonpatch"
)

// Settings is Claude Code's settings.json: the file's own text is edited in
// place (jsonpatch), so content ccx does not own survives a switch — key
// order, values, user blocks are never re-sorted or re-marshaled; fresh env
// keys land at the end of the env block and a replaced key keeps its line.
// The WHITESPACE is a different story (owner decision 2026-11-28): every
// switch ends with PrettyPrint — a 2-space indent and one trailing newline,
// superseding the old byte-for-byte formatting preservation (which was
// deliberately stricter than bash-ccx's jq round-trip).
type Settings struct {
	raw []byte
}

// LoadSettings reads settings.json in full (including unknown fields).
func LoadSettings(path string) (*Settings, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from the owning config
	if err != nil {
		return nil, fmt.Errorf("models: read %s: %w", path, err)
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("models: %s is not valid JSON", path)
	}

	return &Settings{raw: raw}, nil
}

// Env returns a copy of the env block (empty map if absent or not an object).
func (s *Settings) Env() map[string]string {
	env := map[string]string{}
	obj, err := jsonpatch.ObjectAt(s.raw, "env")
	if err != nil {
		return env
	}
	for _, e := range obj.Entries {
		var v string
		if err := json.Unmarshal(s.raw[e.ValStart:e.ValEnd], &v); err == nil {
			env[e.Key] = v
		}
	}

	return env
}

// PatchEnv applies the switch to the env block: stale keys (past-profile
// leftovers) are cut out, fresh keys replace existing ones in place or
// append at the end of the block (sorted — stable diffs). A missing env
// block is created at the end of the file in the file's own indentation
// style; an env that is not an object is an error — the file is left alone.
func (s *Settings) PatchEnv(stale []string, fresh map[string]string) error {
	top, err := jsonpatch.ObjectAt(s.raw)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}

	if e := top.Find("env"); e == nil {
		blk, err := buildEnvBlock(s.raw, fresh)
		if err != nil {
			return err
		}
		if s.raw, err = jsonpatch.Set(s.raw, nil, "env", blk); err != nil {
			return fmt.Errorf("settings: creating the env block: %w", err)
		}

		return nil
	} else if s.raw[e.ValStart] != '{' {
		return errors.New("settings: env is not an object — settings.json untouched")
	}

	for _, k := range stale {
		if s.raw, err = jsonpatch.Delete(s.raw, []string{"env"}, k); err != nil {
			return fmt.Errorf("settings: dropping env.%s: %w", k, err)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(fresh)) {
		vb, err := json.Marshal(fresh[k])
		if err != nil {
			return fmt.Errorf("settings: marshal env.%s: %w", k, err)
		}
		if s.raw, err = jsonpatch.Set(s.raw, []string{"env"}, k, vb); err != nil {
			return fmt.Errorf("settings: setting env.%s: %w", k, err)
		}
	}

	return nil
}

// SetModelPin pins the selected model and the provider allowlist: the model
// key is replaced in place or appended; availableModels carries ALL the
// provider's model ids in file order — the /model picker shows every
// provider model and hides the built-in families none of them map to
// (Fable, …). enforceAvailableModels is deliberately NOT written and a
// leftover one is wiped: with enforce on Claude Code ignores
// ANTHROPIC_DEFAULT_MODEL (docs), which would break the Default-row
// steering — and with the full list it is redundant anyway.
func (s *Settings) SetModelPin(model string, allowed []string) error {
	avail, err := json.Marshal(allowed)
	if err != nil {
		return fmt.Errorf("settings: marshal availableModels: %w", err)
	}
	if s.raw, err = jsonpatch.Set(s.raw, nil, "model", mustMarshal(model)); err != nil {
		return fmt.Errorf("settings: pinning model: %w", err)
	}
	if s.raw, err = jsonpatch.Set(s.raw, nil, "availableModels", avail); err != nil {
		return fmt.Errorf("settings: pinning availableModels: %w", err)
	}
	if s.raw, err = jsonpatch.Delete(s.raw, nil, "enforceAvailableModels"); err != nil {
		return fmt.Errorf("settings: dropping enforceAvailableModels: %w", err)
	}

	return nil
}

// ClearModelPins — the modelless-provider counterpart of SetModelPin:
// deletes the top-level model, availableModels and enforceAvailableModels
// keys. The pin pair is ccx-owned wholesale — a leftover from the previous
// provider would pin foreign models onto the default lineup — so a switch
// to a provider without models DELETES it, not empties it.
func (s *Settings) ClearModelPins() error {
	var err error
	for _, key := range []string{"model", "availableModels", "enforceAvailableModels"} {
		if s.raw, err = jsonpatch.Delete(s.raw, nil, key); err != nil {
			return fmt.Errorf("settings: dropping %s: %w", key, err)
		}
	}

	return nil
}

// SetModelSettings writes the provider's per-model effort map —
// modelSettings.<bare id>.effortLevel (docs: the map is keyed by the
// canonical bare model id; a [1m]-suffixed session model matches the same
// entry). The key is ccx-owned wholesale (like availableModels): the whole
// object is replaced in place on every switch, so entries outside the
// current provider — manual ones included — die; an empty map deletes the
// key entirely.
func (s *Settings) SetModelSettings(entries map[string]string) error {
	if len(entries) == 0 {
		raw, err := jsonpatch.Delete(s.raw, nil, "modelSettings")
		if err != nil {
			return fmt.Errorf("settings: dropping modelSettings: %w", err)
		}
		s.raw = raw

		return nil
	}
	ms := make(map[string]map[string]string, len(entries))
	for id, level := range entries {
		ms[id] = map[string]string{"effortLevel": level}
	}
	raw, err := json.Marshal(ms)
	if err != nil {
		return fmt.Errorf("settings: marshal modelSettings: %w", err)
	}
	if s.raw, err = jsonpatch.Set(s.raw, nil, "modelSettings", raw); err != nil {
		return fmt.Errorf("settings: pinning modelSettings: %w", err)
	}

	return nil
}

// SetAdvisorModel pins the advisorModel settings key (the advisor alias:
// fable/opus/sonnet/haiku). Called only when a provider model qualifies —
// the first adviser-flagged model carrying a role flag; otherwise the key
// is NOT touched: unlike modelSettings, advisorModel is not ccx-owned
// wholesale, an existing value survives a provider without adviser models.
func (s *Settings) SetAdvisorModel(alias string) error {
	raw, err := jsonpatch.Set(s.raw, nil, "advisorModel", mustMarshal(alias))
	if err != nil {
		return fmt.Errorf("settings: pinning advisorModel: %w", err)
	}
	s.raw = raw

	return nil
}

// PrettyPrint normalizes the file's formatting: a 2-space indent and a single
// trailing newline. json.Indent rewrites WHITESPACE ONLY — key order, values,
// string escapes and every ccx-foreign byte of content survive untouched;
// nothing is re-sorted or re-marshaled. This is the owner-decided formatting
// policy (2026-11-28) and supersedes the old byte-for-byte whitespace
// preservation: every switch leaves the file in the canonical pretty form
// (the canonical form is a fixpoint — re-printing it changes nothing).
func (s *Settings) PrettyPrint() error {
	var out bytes.Buffer
	if err := json.Indent(&out, s.raw, "", "  "); err != nil {
		return fmt.Errorf("settings: pretty-print: %w", err)
	}
	// json.Indent copies the document's own leading/trailing whitespace (the
	// patcher leaves a trailing newline behind) — the canonical form carries
	// exactly one: trimmed both ends, then a single '\n'.
	s.raw = append(bytes.TrimSpace(out.Bytes()), '\n')

	return nil
}

// Bytes returns the patched file text.
func (s *Settings) Bytes() []byte {
	return s.raw
}

// buildEnvBlock renders a brand-new env block in the file's own style: the
// indent unit is taken from the top level, entries sit one unit deeper. The
// unit is only an indent when it is ALL spaces/tabs: IndentOf scans back to
// the line start without checking the characters, so on a compact
// (indent-less) file it returns the '{' before the first key — unit="{" used
// to render a {{-prefixed block that the patcher's json.Valid gate rejects
// (the same quirk appendEntry's TrimLeft guard works around — set.go).
func buildEnvBlock(file []byte, fresh map[string]string) ([]byte, error) {
	unit := "  "
	if top, err := jsonpatch.ObjectAt(file); err == nil && len(top.Entries) > 0 {
		if u := jsonpatch.IndentOf(file, top.Entries[0].KeyStart); u != "" && strings.TrimLeft(u, " \t") == "" {
			unit = u
		}
	}

	var b strings.Builder
	b.WriteString("{\n")
	inner := unit + unit
	keys := slices.Sorted(maps.Keys(fresh))
	for i, k := range keys {
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, fmt.Errorf("settings: marshal env key %s: %w", k, err)
		}
		b.WriteString(inner)
		b.Write(kb)
		b.WriteString(": ")
		b.Write(mustMarshal(fresh[k]))
		if i < len(keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString(unit)
	b.WriteByte('}')

	return []byte(b.String()), nil
}

// mustMarshal — strings always marshal; the error is unreachable.
func mustMarshal(v string) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`""`)
	}

	return b
}
