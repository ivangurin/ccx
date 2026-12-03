package jsonfile_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
	"github.com/stretchr/testify/require"
)

type sample struct {
	Name  string            `json:"name"`
	Items map[string]string `json:"items,omitempty"`
}

func TestWriteAtomicJSON_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	in := sample{Name: "zai", Items: map[string]string{"a": "b"}}

	require.NoError(t, jsonfile.WriteAtomicJSON(path, in, 0o600))

	var out sample
	require.NoError(t, jsonfile.ReadJSON(path, &out))
	require.Equal(t, in, out)
}

func TestWriteAtomicJSON_SetsPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows chmod toggles only the read-only bit — perms parity is a unix invariant")
	}

	path := filepath.Join(t.TempDir(), "data.json")

	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "x"}, 0o600))

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestWriteAtomicJSON_PreservesExistingPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows chmod toggles only the read-only bit — perms parity is a unix invariant")
	}

	path := filepath.Join(t.TempDir(), "data.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0o644)) //nolint:gosec // deliberate perms for the preservation test

	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "x"}, 0o600))

	// bash-ccx invariant: atomic replacement keeps the file's original perms
	// (chmod tmp to the target's perms BEFORE rename).
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), info.Mode().Perm())
}

func TestWriteAtomicJSON_NoTmpLeftovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")

	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "x"}, 0o600))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "data.json", entries[0].Name())
}

func TestWriteAtomicJSON_CreatesMissingDir(t *testing.T) {
	// mkdir -p semantics: backup/log directories are created on write (as in bash-ccx)
	path := filepath.Join(t.TempDir(), "no-such-dir", "data.json")

	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "x"}, 0o600))

	var out sample
	require.NoError(t, jsonfile.ReadJSON(path, &out))
	require.Equal(t, "x", out.Name)
}

func TestWriteAtomicJSON_OverwritesContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "first"}, 0o600))

	require.NoError(t, jsonfile.WriteAtomicJSON(path, sample{Name: "second"}, 0o600))

	var out sample
	require.NoError(t, jsonfile.ReadJSON(path, &out))
	require.Equal(t, "second", out.Name)
}

func TestReadJSON_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")

	err := jsonfile.ReadJSON(path, &sample{})
	require.Error(t, err)
}

func TestReadRaw_ReturnsFileBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"raw": true}`), 0o600))

	data, err := jsonfile.ReadRaw(path)
	require.NoError(t, err)
	require.Equal(t, `{"raw": true}`, string(data))
}

func TestReadRaw_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")

	_, err := jsonfile.ReadRaw(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "jsonfile: read")
}
