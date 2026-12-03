package updater

import (
	"context"
	"fmt"
	"strings"
)

// sumsName — the release's checksum asset: release.yml writes it with
// sha256sum over every zip of the release.
const sumsName = "SHA256SUMS.txt"

// FetchSums — the release's SHA256SUMS.txt as name → sha256, through
// the asset named exactly sumsName. Lines are sha256sum's "<sha>  <name>"
// (two spaces); anything that isn't that shape is skipped — a garbage
// sums file then fails Verify on the missing asset name, the same safe
// abort, so skipping opens no hole.
func (s *Service) FetchSums(ctx context.Context, r Release) (map[string]string, error) {
	for _, a := range r.Assets {
		if a.Name != sumsName {
			continue
		}

		data, err := s.Download(ctx, a)
		if err != nil {
			return nil, err
		}

		return parseSums(data), nil
	}

	return nil, fmt.Errorf("updater: release %s carries no %s", r.TagName, sumsName)
}

// parseSums — sha256sum lines into the map. The \r trim: CI writes LF,
// but a hand-regenerated file on windows would be CRLF.
func parseSums(data []byte) map[string]string {
	sums := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		sha, name, ok := strings.Cut(line, "  ")
		if !ok || sha == "" || name == "" {
			continue
		}
		sums[name] = sha
	}

	return sums
}
