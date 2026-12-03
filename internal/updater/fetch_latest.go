package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// FetchLatest — the latest release from the GitHub API: tag_name plus
// the asset list (the payload subset Release decodes). A non-200 answer
// is an error carrying the status — GitHub's rate limit (403) must read
// as a rate limit, not as a decode failure.
func (s *Service) FetchLatest(ctx context.Context) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.releaseURL, nil)
	if err != nil {
		return Release{}, fmt.Errorf("updater: latest release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := s.hc.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("updater: fetch latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("updater: fetch latest release: %s", resp.Status)
	}

	var out Release
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Release{}, fmt.Errorf("updater: decode latest release: %w", err)
	}

	return out, nil
}
