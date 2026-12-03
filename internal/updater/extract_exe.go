package updater

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
)

// exeName — the release zip's payload: release.yml packs the binary at the
// zip ROOT as ccx.exe (the formula lesson generalizes — a per-arch build
// name at the root breaks consumers).
const exeName = "ccx.exe"

// ExtractExe — the release zip's root ccx.exe entry as raw bytes: the
// bytes that replace the running image. The release's SHA256SUMS cover the
// ZIP asset itself, so the caller verifies the downloaded bytes first and
// extracts after (the amendment of 2026-12-03: verification stays on the
// zip, extraction produces what gets installed). A zip without a root
// ccx.exe is an error naming the entries found — fail closed, no install:
// an entry under a directory does not count (the name must be exactly
// ccx.exe; Go's archive/zip models directories only with a trailing slash,
// so name equality is directory-safe by construction).
func ExtractExe(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("updater: open release zip: %w", err)
	}
	for _, f := range zr.File {
		if f.Name != exeName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("updater: open %s: %w", exeName, err)
		}
		exe, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("updater: read %s: %w", exeName, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("updater: close %s: %w", exeName, closeErr)
		}

		return exe, nil
	}

	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}

	return nil, fmt.Errorf("updater: release zip carries no root %s (entries: %s)",
		exeName, strings.Join(names, ", "))
}
