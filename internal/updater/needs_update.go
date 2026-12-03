package updater

import (
	"strconv"
	"strings"
)

// NeedsUpdate — is the latest release newer than the running build?
// Both sides drop ONE leading "v" (release tags carry it, the baked
// cli.Version never does). A "dev" current always updates: comparing the
// literal "dev" against v-tags would lie. Equal strings are up to date.
// Otherwise the dot-separated fields compare NUMERICALLY — v0.10.0 is
// newer than v0.9.0, which a lexical compare gets backwards — a missing
// field counts as 0 (v0.9 ≡ v0.9.0), and the first differing field
// decides. A field that isn't a number counts as 0 too: this repo's
// tags are plain major.minor.patch, anything else is a release-pipeline
// surprise, and "not newer" is the safe answer.
func NeedsUpdate(current, latest string) bool {
	current = strings.TrimPrefix(current, "v")
	latest = strings.TrimPrefix(latest, "v")
	if current == "dev" {
		return true
	}
	if current == latest {
		return false
	}

	cur, lat := strings.Split(current, "."), strings.Split(latest, ".")
	for i := range max(len(cur), len(lat)) {
		c, l := numField(cur, i), numField(lat, i)
		if l > c {
			return true
		}
		if l < c {
			return false
		}
	}

	return false
}

// numField — field i as a number: out of range or non-numeric is 0.
func numField(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	v, err := strconv.Atoi(parts[i])
	if err != nil {
		return 0
	}

	return v
}
