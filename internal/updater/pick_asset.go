package updater

import "strings"

// PickAsset — the release asset for this windows arch: the name prefix
// ccx-windows-<goarch>- (release.yml names the zips
// ccx-windows-<arch>-<tag>.zip; the tag tail is not matched — any
// tag's zip fits). The command only ever runs on windows, so no GOOS
// aliasing exists. The prefix carries the trailing dash: a bare
// ccx-windows-<goarch> name must not match.
func PickAsset(r Release, goarch string) (Asset, bool) {
	prefix := "ccx-windows-" + goarch + "-"
	for _, a := range r.Assets {
		if strings.HasPrefix(a.Name, prefix) {
			return a, true
		}
	}

	return Asset{}, false
}
