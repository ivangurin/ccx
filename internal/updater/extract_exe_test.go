// extract_exe tests: the release zip's payload extraction. The zips are
// built in-test with archive/zip's writer — the reader must prove itself
// against real zip structure (directory entries, nested names, deflate),
// not against hand-rolled byte slices.
package updater_test

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

// zipEntry — one entry of the test zip: name and content (nil content on a
// name ending in "/" is a directory entry).
type zipEntry struct {
	name    string
	content []byte
}

// zipBytes — a zip built in-test from the entries, in order.
func zipBytes(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		require.NoError(t, err)
		if len(e.content) > 0 {
			_, err = w.Write(e.content)
			require.NoError(t, err)
		}
	}
	require.NoError(t, zw.Close())

	return buf.Bytes()
}

func TestExtractExe_ReturnsRootEntryBytes(t *testing.T) {
	exe := []byte("the extracted exe bytes — distinctive content")
	data := zipBytes(t,
		zipEntry{name: "ccx.exe", content: exe},
		zipEntry{name: "README.txt", content: []byte("release notes")},
	)

	got, err := updater.ExtractExe(data)

	require.NoError(t, err)
	require.Equal(t, exe, got)
}

// A ccx.exe under a directory is NOT the root entry — the name must be
// exactly ccx.exe — and the error names the entries found (fail closed).
func TestExtractExe_NestedExeDoesNotCount(t *testing.T) {
	data := zipBytes(t,
		zipEntry{name: "bin/", content: nil},
		zipEntry{name: "bin/ccx.exe", content: []byte("nested")},
	)

	_, err := updater.ExtractExe(data)

	require.Error(t, err)
	require.Contains(t, err.Error(), "bin/ccx.exe")
}

// A directory entry named ccx.exe/ carries the trailing slash (Go's
// archive/zip models directories only with it), so it is not the root exe
// either.
func TestExtractExe_DirectoryNamedExeDoesNotCount(t *testing.T) {
	data := zipBytes(t,
		zipEntry{name: "ccx.exe/", content: nil},
		zipEntry{name: "ccx.exe/readme", content: []byte("inside")},
	)

	_, err := updater.ExtractExe(data)

	require.Error(t, err)
	require.Contains(t, err.Error(), "ccx.exe/")
}

// An empty zip (a broken release) is the same fail-closed error.
func TestExtractExe_EmptyZip(t *testing.T) {
	_, err := updater.ExtractExe(zipBytes(t))

	require.Error(t, err)
	require.Contains(t, err.Error(), "ccx.exe")
}

// Garbage that is not a zip is an error, not a panic.
func TestExtractExe_NotAZip(t *testing.T) {
	_, err := updater.ExtractExe([]byte("definitely not a zip"))

	require.Error(t, err)
}
