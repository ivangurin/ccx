// NeedsUpdate tests: the update gate. The pins that matter: a dev build
// always updates (its baked version is literally "dev" — comparing that
// against v-tags would lie), equal is up to date, and the field compare
// is NUMERIC — v0.10.0 is newer than v0.9.0, which a lexical compare
// gets backwards.
package updater_test

import (
	"testing"

	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

// v090 — the table's workhorse version (goconst: the bare literal would
// repeat past the configured threshold).
const v090 = "v0.9.0"

func TestNeedsUpdate(t *testing.T) {
	cases := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{"dev vs any tag", "dev", "v0.1.0", true},
		{"equal", v090, v090, false},
		{"older numeric field", v090, "v0.10.0", true},
		{"newer than latest", "v0.10.0", v090, false},
		{"patch bump", v090, "v0.9.1", true},
		{"major bump", "v0.9.9", "v1.0.0", true},
		{"current lacks the v", "0.9.0", "v0.9.1", true},
		{"latest missing field is zero", v090, "v0.9", false},
		{"current missing field is zero", "v0.9", v090, false},
		{"non-numeric field counts as zero", "v0.9.x", v090, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, updater.NeedsUpdate(tc.current, tc.latest))
		})
	}
}
