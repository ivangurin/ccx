// fetch tests: the GitHub-facing operations against httptest fakes
// shaped like release.yml's output — the releases/latest JSON, the zips,
// SHA256SUMS.txt — with NewService(nil, ts.URL) pointing the endpoint at
// the fake (the base seam). The catalog JSON is a hand-written GitHub
// payload, not marshaled from updater.Release: the decode must prove
// itself against the real wire shape, not against our own tags.
package updater_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ivangurin/ccx/internal/updater"
	"github.com/stretchr/testify/require"
)

const (
	fetchTag   = "v0.1.2"
	fetchAsset = "ccx-windows-amd64-" + fetchTag + ".zip"
	macAsset   = "ccx-mac-arm64-" + fetchTag + ".zip"
)

// releaseBody — GitHub's releases/latest payload for the fake (extra
// fields on purpose: the decode must skip what it doesn't know); BASE
// is swapped for the server's URL when served.
const releaseBody = `{"tag_name":"v0.1.2","name":"ccx v0.1.2","prerelease":false,"assets":[` +
	`{"name":"ccx-mac-arm64-v0.1.2.zip","size":4200,"browser_download_url":"BASE/ccx-mac-arm64-v0.1.2.zip"},` +
	`{"name":"ccx-windows-arm64-v0.1.2.zip","size":4300,"browser_download_url":"BASE/ccx-windows-arm64-v0.1.2.zip"},` +
	`{"name":"ccx-windows-amd64-v0.1.2.zip","size":4400,"browser_download_url":"BASE/ccx-windows-amd64-v0.1.2.zip"},` +
	`{"name":"SHA256SUMS.txt","size":200,"browser_download_url":"BASE/SHA256SUMS.txt"}]}`

// newFakeRelease — the Task 9 release shape as one server: the asset
// catalog, SHA256SUMS.txt over the mac and amd64 zips, and the amd64
// zip's bytes. Returns the service aimed at the fake and the bytes the
// amd64 zip serves.
func newFakeRelease(t *testing.T) (*updater.Service, []byte) {
	t.Helper()

	asset := []byte("the amd64 zip bytes")
	macSum, assetSum := sha256.Sum256([]byte("the mac zip bytes")), sha256.Sum256(asset)
	sums := fmt.Sprintf("%s  %s\n%s  %s\n",
		hex.EncodeToString(macSum[:]), macAsset, hex.EncodeToString(assetSum[:]), fetchAsset)

	var ts *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/ivangurin/ccx/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.ReplaceAll(releaseBody, "BASE", ts.URL)))
	})
	mux.HandleFunc("/"+fetchAsset, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(asset)
	})
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sums))
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	return updater.NewService(nil, ts.URL), asset
}

// newCatalogServer — the asset catalog with NO files behind the
// download URLs: every download 404s.
func newCatalogServer(t *testing.T) *updater.Service {
	t.Helper()

	var ts *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/ivangurin/ccx/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.ReplaceAll(releaseBody, "BASE", ts.URL)))
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	return updater.NewService(nil, ts.URL)
}

func TestFetchLatest_ParsesTagAndAssets(t *testing.T) {
	s, _ := newFakeRelease(t)

	rel, err := s.FetchLatest(context.Background())

	require.NoError(t, err)
	require.Equal(t, fetchTag, rel.TagName)
	require.Len(t, rel.Assets, 4)
	require.Equal(t, macAsset, rel.Assets[0].Name)
	require.Equal(t, fetchAsset, rel.Assets[2].Name)
	// browser_download_url survives the decode as an absolute, usable URL
	require.True(t, strings.HasPrefix(rel.Assets[2].BrowserDownloadURL, "http://127.0.0.1:"))
	require.True(t, strings.HasSuffix(rel.Assets[2].BrowserDownloadURL, "/"+fetchAsset))
}

func TestDownload_ReturnsAssetBytes(t *testing.T) {
	s, asset := newFakeRelease(t)

	rel, err := s.FetchLatest(context.Background())
	require.NoError(t, err)
	a, ok := updater.PickAsset(rel, "amd64")
	require.True(t, ok)

	data, err := s.Download(context.Background(), a)

	require.NoError(t, err)
	require.Equal(t, asset, data)
}

func TestFetchSums_ParsesLinesIntoMap(t *testing.T) {
	s, asset := newFakeRelease(t)

	rel, err := s.FetchLatest(context.Background())
	require.NoError(t, err)
	sums, err := s.FetchSums(context.Background(), rel)

	require.NoError(t, err)
	assetSum := sha256.Sum256(asset)
	require.Len(t, sums, 2)
	require.Contains(t, sums, macAsset)
	require.Equal(t, hex.EncodeToString(assetSum[:]), sums[fetchAsset])
}

// The whole core path the update command drives: fetch → gate → pick →
// download → sums → verify. The served bytes verify clean end to end.
func TestCoreFlow_ServedReleaseVerifies(t *testing.T) {
	s, asset := newFakeRelease(t)
	ctx := context.Background()

	rel, err := s.FetchLatest(ctx)
	require.NoError(t, err)
	require.True(t, updater.NeedsUpdate("dev", rel.TagName))

	a, ok := updater.PickAsset(rel, "amd64")
	require.True(t, ok)

	data, err := s.Download(ctx, a)
	require.NoError(t, err)

	sums, err := s.FetchSums(ctx, rel)
	require.NoError(t, err)

	require.NoError(t, updater.Verify(sums, a.Name, data))
	require.Equal(t, asset, data)
}

// The sums parser keeps only "<sha>  <name>" lines: a line without the
// two-space separator, an empty sha, an empty name, a CRLF ending, the
// trailing newline — skipped, the real lines intact. A wholly-garbage
// file then fails Verify on the missing asset name (the same safe
// abort), so skipping opens no hole.
func TestFetchSums_SkipsNonSumsLines(t *testing.T) {
	var ts *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/ivangurin/ccx/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.ReplaceAll(releaseBody, "BASE", ts.URL)))
	})
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("no separator here\naaa  \n  name-only.zip\nbbb  good.zip\r\n\n"))
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	s := updater.NewService(nil, ts.URL)

	rel, err := s.FetchLatest(context.Background())
	require.NoError(t, err)
	sums, err := s.FetchSums(context.Background(), rel)

	require.NoError(t, err)
	require.Equal(t, map[string]string{"good.zip": "bbb"}, sums)
}

// A release without SHA256SUMS.txt (the pre-Task-9 pipeline) is an
// error naming the release and the missing file: unverified bytes never
// install.
func TestFetchSums_NoSumsAsset(t *testing.T) {
	_, err := updater.NewService(nil, "").FetchSums(context.Background(), updater.Release{TagName: fetchTag})

	require.ErrorContains(t, err, "SHA256SUMS.txt")
	require.ErrorContains(t, err, fetchTag)
}

// The sums download failing is FetchSums' error too (it rides Download).
func TestFetchSums_DownloadError(t *testing.T) {
	s := newCatalogServer(t)

	rel, err := s.FetchLatest(context.Background())
	require.NoError(t, err)

	_, err = s.FetchSums(context.Background(), rel)

	require.Error(t, err)
}

// A 404 behind a catalogued URL is an error naming the asset and the
// status.
func TestDownload_HTTPError(t *testing.T) {
	s := newCatalogServer(t)

	rel, err := s.FetchLatest(context.Background())
	require.NoError(t, err)
	a, ok := updater.PickAsset(rel, "amd64")
	require.True(t, ok)

	_, err = s.Download(context.Background(), a)

	require.ErrorContains(t, err, "404")
	require.ErrorContains(t, err, fetchAsset)
}

// A malformed download URL fails at request build time.
func TestDownload_BadURL(t *testing.T) {
	_, err := updater.NewService(nil, "").Download(context.Background(),
		updater.Asset{Name: "x.zip", BrowserDownloadURL: "://bad"})

	require.Error(t, err)
}

// A dead server (connection refused) surfaces as an error, not a hang.
func TestDownload_Unreachable(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	ts.Close()

	_, err := updater.NewService(nil, "").Download(context.Background(),
		updater.Asset{Name: "x.zip", BrowserDownloadURL: ts.URL + "/x.zip"})

	require.Error(t, err)
}

// A non-200 from the API is an error carrying the status — GitHub's
// rate limit (403) must read as a rate limit, not as a decode failure.
func TestFetchLatest_HTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(ts.Close)

	_, err := updater.NewService(nil, ts.URL).FetchLatest(context.Background())

	require.ErrorContains(t, err, "403")
}

// Garbage from the API is a decode error, not a panic.
func TestFetchLatest_BadJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	t.Cleanup(ts.Close)

	_, err := updater.NewService(nil, ts.URL).FetchLatest(context.Background())

	require.Error(t, err)
}

// A closed server (connection refused) surfaces as an error, not a hang.
func TestFetchLatest_Unreachable(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	ts.Close()

	_, err := updater.NewService(nil, ts.URL).FetchLatest(context.Background())

	require.Error(t, err)
}

// A malformed base fails at request build time — the seam refuses to
// construct a broken endpoint silently.
func TestFetchLatest_BadBase(t *testing.T) {
	_, err := updater.NewService(nil, "://bad").FetchLatest(context.Background())

	require.Error(t, err)
}
