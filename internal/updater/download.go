package updater

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// Download — one asset's bytes from its browser_download_url (an
// absolute URL from the release payload; the test fake serves it from
// the same server). Zips are a few MB — read into memory, the verifier
// hashes the bytes anyway.
func (s *Service) Download(ctx context.Context, a Asset) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BrowserDownloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("updater: asset %s request: %w", a.Name, err)
	}

	resp, err := s.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("updater: download %s: %w", a.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("updater: download %s: %s", a.Name, resp.Status)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("updater: download %s: %w", a.Name, err)
	}

	return data, nil
}
