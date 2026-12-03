// Package updater — the portable core of ccx update (the windows-only
// command): fetch the latest GitHub release, pick the windows asset for
// the running arch, verify its sha256 against the release's
// SHA256SUMS.txt, and decide whether the running build is older. No
// build tags live here — the package compiles and is unit-tested on
// darwin; only the command registration and the self-replace tail are
// windows-tagged (internal/cli). The update flow's hard rule starts
// here: Verify fails BEFORE any local side effect — a mismatch aborts
// with the old binary untouched.
//
// One operation per file: updater.go (Service, NewService, the consts
// and the release types), fetch_latest.go, pick_asset.go, download.go,
// fetch_sums.go, verify.go, needs_update.go.
package updater

import "net/http"

const (
	// defaultBase — the GitHub API root.
	defaultBase = "https://api.github.com"
	// releasePath — the latest-release endpoint path under any base: the
	// production const below and the NewService test seam share it.
	releasePath = "/repos/ivangurin/ccx/releases/latest"
	// releaseAPI — the production endpoint in full; NewService's empty
	// base lands here.
	releaseAPI = defaultBase + releasePath
)

// Release — the subset of the releases/latest payload the updater
// needs: the tag and the asset list.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

// Asset — one release file: its name (PickAsset's key, Verify's sums
// key) and its browser_download_url (Download's target).
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Service — the release client: one endpoint (releases/latest) plus the
// asset downloads it points at. Unauthenticated: GitHub's 60 req/hr per
// IP is ample for a hand-run update.
type Service struct {
	hc         *http.Client
	releaseURL string
}

// NewService builds the client. hc nil → http.DefaultClient; base "" →
// the production endpoint (releaseAPI) — a non-empty base is the test
// seam (an httptest server), the endpoint path stays the same.
func NewService(hc *http.Client, base string) *Service {
	if hc == nil {
		hc = http.DefaultClient
	}
	releaseURL := releaseAPI
	if base != "" {
		releaseURL = base + releasePath
	}

	return &Service{hc: hc, releaseURL: releaseURL}
}
