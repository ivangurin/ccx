package tester_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	suite_provider "github.com/ivangurin/ccx/internal/pkg/suite/provider"
	"github.com/ivangurin/ccx/internal/services/tester"
	"github.com/stretchr/testify/require"
)

const (
	probeModelID = "glm-4.6"
	testVersion  = "test"
)

// anthropicUpstream — an Anthropic-compatible upstream: a hi probe gets a
// minimal non-stream message back; the fail mode ("" answers 200) decides
// the probe result per call.
func anthropicUpstream(t *testing.T, failModel string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model == failModel {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"model not found"}}`))

			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"` + req.Model + `","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)

	return srv
}

// writeProviders saves a providers.json into the sandbox.
func writeProviders(t *testing.T, sp *suite_provider.Provider, p *models.Providers) {
	t.Helper()
	require.NoError(t, config.SaveProviders(sp.Config.ProvidersPath(), p))
}

// newProviders — an empty providers root; chain .With to add profiles.
func newProviders() *providersBuilder {
	return &providersBuilder{p: &models.Providers{Providers: models.ProfileMap{}}}
}

type providersBuilder struct {
	p *models.Providers
}

func (b *providersBuilder) With(key string, prof *models.Profile) *providersBuilder {
	b.p.Providers.Set(key, prof)

	return b
}

// done unwraps the builder for SaveProviders.
func (b *providersBuilder) done() *models.Providers { return b.p }

func anthropicProfile(baseURL string, ms ...models.Model) *models.Profile {
	return &models.Profile{
		Name:      "z.ai",
		Protocol:  models.ProtocolAnthropic,
		BaseURL:   baseURL,
		AuthToken: "secret",
		Models:    ms,
	}
}

func TestTest_AllHealthy(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
		up.URL,
		models.Model{ID: probeModelID, Default: true},
		models.Model{ID: "glm-4-air"},
	)).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.Len(t, report.Providers, 1)
	res := report.Providers[0]
	require.Equal(t, "zai", res.Key)
	require.NoError(t, res.Err)
	require.Len(t, res.Models, 2)
	require.NoError(t, res.Models[0].Err)
	require.NoError(t, res.Models[1].Err)
	require.Equal(t, 1, report.ProvidersOK)
	require.Equal(t, 2, report.ModelsOK)
}

// The api_key field is schema history: an api_key-only legacy profile has no
// credential — the structural check names auth_token, and the dead field's
// value never reaches the probe.
func TestTest_APIKeyOnlyLegacyProfile(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	require.NoError(t, os.WriteFile(sp.Config.ProvidersPath(), fmt.Appendf(nil,
		`{"providers": {"old": {"name": "Old", "protocol": "anthropic", "base_url": %q,
		"api_key": "native-key", "models": [{"id": %q, "default": true}]}}}`,
		up.URL, probeModelID), 0o600))

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.Equal(t, "old", res.Key)
	require.ErrorContains(t, res.Err, "auth_token is empty")
	require.Empty(t, res.Models)
}

// A modelless provider passes the structural check and fires zero probes —
// the daemon starts, nothing model-related is exercised (the summary
// therefore shows 0 models for it).
func TestTest_ModellessProviderStructuralOnly(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("anthropic-acct", &models.Profile{
		Name:      "Anthropic account",
		Protocol:  models.ProtocolAnthropic,
		BaseURL:   up.URL,
		AuthToken: "secret",
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.Equal(t, "anthropic-acct", res.Key)
	require.NoError(t, res.Err, "no 'no models listed' failure — modelless is valid")
	require.Empty(t, res.Models)
	require.Equal(t, 1, report.ProvidersOK)
	require.Equal(t, 0, report.TotalModels)
}

// The spec's flagship provider: modelless AND tokenless (the Anthropic
// account — Claude Code supplies its own credential). No probes fire, so
// the credential check must not demand a token: a probe-without-token 401
// is the only thing the structural credential gate exists to prevent.
func TestTest_ModellessProviderWithoutTokenPasses(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("anthropic-acct", &models.Profile{
		Name:     "Anthropic account",
		Protocol: models.ProtocolAnthropic,
		BaseURL:  up.URL,
		// no auth_token — Claude Code's own account authenticates
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.NoError(t, res.Err, "zero probes fire — no credential to demand")
	require.Empty(t, res.Models)
	require.Equal(t, 1, report.ProvidersOK)
}

func TestTest_ProviderError_Structural(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp, newProviders().With("broken", &models.Profile{
		Name:     "Broken",
		Protocol: models.ProtocolOpenAI,
		// no base_url — the structural error
		Models: []models.Model{{ID: "gpt", Default: true}},
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.Equal(t, "broken", res.Key)
	require.ErrorContains(t, res.Err, "base_url")
	// models are not probed on a broken provider
	require.Empty(t, res.Models)
	require.Equal(t, 0, report.ProvidersOK)
}

func TestTest_ProviderError_NoCredential(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("openai-api", &models.Profile{
		Name:     "OpenAI",
		Protocol: models.ProtocolOpenAI,
		BaseURL:  up.URL,
		// no auth_token / api_key — a pass-through probe is guaranteed 401
		Models: []models.Model{{ID: "gpt", Default: true}},
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.ErrorContains(t, res.Err, "auth_token is empty")
	require.Empty(t, res.Models)
}

func TestTest_ProviderError_UnknownProtocol(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp, newProviders().With("weird", &models.Profile{
		Name:     "Weird",
		Protocol: models.Protocol("mistral"),
		Models:   []models.Model{{ID: "m", Default: true}},
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.ErrorContains(t, report.Providers[0].Err, "unknown protocol")
}

func TestTest_ProviderError_StructuralModels(t *testing.T) {
	t.Run("no id", func(t *testing.T) {
		sp := suite_provider.NewProvider(t)
		up := anthropicUpstream(t, "")
		writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
			up.URL,
			models.Model{ID: "", Default: true},
		)).done())

		report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

		require.ErrorContains(t, report.Providers[0].Err, "no id")
	})
	t.Run("duplicate id", func(t *testing.T) {
		sp := suite_provider.NewProvider(t)
		up := anthropicUpstream(t, "")
		writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
			up.URL,
			models.Model{ID: probeModelID},
			models.Model{ID: probeModelID},
		)).done())

		report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

		require.ErrorContains(t, report.Providers[0].Err, "duplicate")
	})
}

func TestTest_ModelError(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "glm-4-air")
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
		up.URL,
		models.Model{ID: probeModelID, Default: true},
		models.Model{ID: "glm-4-air"},
	)).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	require.NoError(t, res.Err)
	require.NoError(t, res.Models[0].Err)
	require.ErrorContains(t, res.Models[1].Err, "400")
	require.Contains(t, res.Models[1].Err.Error(), "model not found")
	require.Equal(t, 1, report.ProvidersOK)
	require.Equal(t, 1, report.ModelsOK)
}

func TestTest_ModelError_ExtractsMessageFromJSON(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	// a verbose Anthropic-style error body — only its message must surface
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","code":"1211","message":"[1211][Unknown Model, please check the model code.]"},"request_id":"req-123"}`))
	}))
	t.Cleanup(srv.Close)
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
		srv.URL,
		models.Model{ID: probeModelID, Default: true},
	)).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	errText := report.Providers[0].Models[0].Err.Error()
	require.Contains(t, errText, "Unknown Model, please check the model code.")
	require.NotContains(t, errText, "request_id")
	require.NotContains(t, errText, "invalid_request_error")
}

func TestTest_AnthropicBracketSuffixStripped(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		requested = append(requested, req.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
		srv.URL,
		models.Model{ID: "glm-5.3[1m]", Default: true},
		models.Model{ID: "glm-5.3-flash[1m]"},
	)).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.NoError(t, report.Providers[0].Models[0].Err)
	require.NoError(t, report.Providers[0].Models[1].Err)
	// the bracket suffix never reaches the upstream: the probe goes out as
	// the bare id (the [1m] marker is a client-side convention)
	require.Equal(t, []string{"glm-5.3", "glm-5.3-flash"}, requested)
	// the display keeps the configured id
	require.Equal(t, "glm-5.3[1m]", report.Providers[0].Models[0].ID)
}

func TestTest_OpenAIBracketSuffixKept(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		requested = append(requested, req.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","object":"chat.completion","model":"m[1m]","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	writeProviders(t, sp, newProviders().With("acme", &models.Profile{
		Name: "acme", Protocol: models.ProtocolOpenAI,
		BaseURL: srv.URL, AuthToken: "s",
		Models: []models.Model{{ID: "m[1m]", Default: true}},
	}).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.NoError(t, report.Providers[0].Models[0].Err)
	// non-anthropic protocols keep the id verbatim
	require.Equal(t, []string{"m[1m]"}, requested)
}

func TestTest_UnreachableUpstream(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(
		"http://127.0.0.1:1",
		models.Model{ID: probeModelID, Default: true},
	)).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	res := report.Providers[0]
	// provider itself is structurally fine — the failure is on the model probe
	require.NoError(t, res.Err)
	require.Len(t, res.Models, 1)
	require.Error(t, res.Models[0].Err)
}

func TestTest_ProviderFilter(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	p := &models.Providers{Providers: models.ProfileMap{}}
	p.Providers.Set("zai", anthropicProfile(up.URL, models.Model{ID: probeModelID, Default: true}))
	p.Providers.Set("other", anthropicProfile(up.URL, models.Model{ID: "m", Default: true}))
	writeProviders(t, sp, p)

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Provider: "zai"})

	require.Len(t, report.Providers, 1)
	require.Equal(t, "zai", report.Providers[0].Key)
}

func TestTest_ProviderFilter_Unknown(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "")
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(up.URL, models.Model{ID: probeModelID, Default: true})).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Provider: "nope"})

	require.Len(t, report.Providers, 1)
	require.ErrorContains(t, report.Providers[0].Err, "unknown provider")
}

func TestTest_ProbeCarriesCredential(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(srv.URL, models.Model{ID: probeModelID, Default: true})).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.NoError(t, report.Providers[0].Models[0].Err)
	require.Equal(t, "Bearer secret", gotAuth)
}

func TestTest_ProbeBody(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	writeProviders(t, sp, newProviders().With("zai", anthropicProfile(srv.URL, models.Model{ID: probeModelID, Default: true})).done())

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.NoError(t, report.Providers[0].Models[0].Err)
	require.Equal(t, probeModelID, body["model"])
	require.InEpsilon(t, 16, body["max_tokens"], 0.001)
	msgs, ok := body["messages"].([]any)
	require.True(t, ok)
	require.Len(t, msgs, 1)
	first, ok := msgs[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "user", first["role"])
}

func TestTest_ReportCounts(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	up := anthropicUpstream(t, "glm-4-air")
	p := &models.Providers{Providers: models.ProfileMap{}}
	p.Providers.Set("zai", anthropicProfile(
		up.URL,
		models.Model{ID: probeModelID, Default: true},
		models.Model{ID: "glm-4-air"},
	))
	p.Providers.Set("broken", &models.Profile{
		Name: "Broken", Protocol: models.ProtocolOpenAI,
		Models: []models.Model{{ID: "gpt", Default: true}},
	})
	writeProviders(t, sp, p)

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.Equal(t, 2, report.TotalProviders)
	require.Equal(t, 1, report.ProvidersOK)
	// a structurally broken provider hides its models from the probe — they
	// are not counted at all (only the ok provider's models enter the total)
	require.Equal(t, 2, report.TotalModels)
	require.Equal(t, 1, report.ModelsOK)
}

func TestTest_NoProvidersFile(t *testing.T) {
	sp := suite_provider.NewProvider(t)
	_ = os.Remove(filepath.Join(sp.Config.Home, "providers.json"))

	report := sp.GetTesterService().Run(sp.Context(), tester.Options{Version: testVersion})

	require.Len(t, report.Providers, 1)
	require.ErrorContains(t, report.Providers[0].Err, "providers.json")
	require.Contains(t, report.Providers[0].Err.Error(), "init")
}
