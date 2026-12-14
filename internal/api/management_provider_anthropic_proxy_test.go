package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/oh-my-cpa/oh-my-cpa/internal/cpa/management"
)

func TestIsAnthropicProviderHost(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://api.anthropic.com/v1/messages", true},
		{"https://API.ANTHROPIC.COM/v1/models", true},
		{"https://api.anthropic.com./v1/models", true},
		{"https://platform.claude.com/v1/oauth/token", true},
		{"https://relay.example.com/v1/messages", false},
		{"http://127.0.0.1:8080/v1/messages", false},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := isAnthropicProviderHost(parsed); got != tc.want {
			t.Fatalf("isAnthropicProviderHost(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestValidateAnthropicProviderURL(t *testing.T) {
	cases := []struct {
		raw     string
		wantErr bool
	}{
		{"https://api.anthropic.com/v1/messages", false},
		{"https://api.anthropic.com:443/v1/messages", false},
		{"https://api.anthropic.com./v1/messages", false},
		{"https://user:secret@api.anthropic.com/v1/messages", true},
		{"https://api.anthropic.com:8443/v1/messages", true},
		{"http://api.anthropic.com/v1/messages", true},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		err = validateAnthropicProviderURL(parsed)
		if tc.wantErr && err == nil {
			t.Fatalf("validateAnthropicProviderURL(%q) = nil, want a refusal", tc.raw)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("validateAnthropicProviderURL(%q) = %v, want nil", tc.raw, err)
		}
	}
}

func TestProbeProviderRoutesAnthropicThroughCPA(t *testing.T) {
	t.Parallel()
	fixture := newProviderTestFixture(t)
	fixture.state.setAPICall(func(payload map[string]any) map[string]any {
		return map[string]any{
			"status_code": http.StatusOK,
			"header":      map[string][]string{"Content-Type": {"application/json"}},
			"body":        `{"id":"msg_1","type":"message"}`,
		}
	})
	probeURL := fixture.baseURL + "/omc/api/v1/management/providers/probe"
	body := func(baseURL, extra string) string {
		return fmt.Sprintf(`{"family":"claude","model":"claude-sonnet-4-6","api_key":"sk-ant-typed","base_url":%q%s}`, baseURL, extra)
	}
	forwarded := func() []map[string]any { return fixture.state.forwardedRequests() }

	// A default proxy field inherits CPA's own route, so the payload omits it.
	resp, raw := doJSON(t, fixture.client, http.MethodPost, probeURL, body("https://api.anthropic.com", ""))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("probe status = %d body %s", resp.StatusCode, raw)
	}
	var outcome ProbeProviderResponseDTO
	if err := json.Unmarshal(raw, &outcome); err != nil {
		t.Fatal(err)
	}
	if !outcome.OK || outcome.StatusCode != http.StatusOK {
		t.Fatalf("probe outcome = %+v, want ok with the upstream status", outcome)
	}
	calls := forwarded()
	if len(calls) != 1 {
		t.Fatalf("forwarded %d requests, want 1", len(calls))
	}
	if calls[0]["url"] != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("forwarded URL = %v, want the Anthropic messages endpoint", calls[0]["url"])
	}
	if _, present := calls[0]["proxy_url"]; present {
		t.Fatalf("forwarded payload carries proxy_url = %v, want it omitted when unset", calls[0]["proxy_url"])
	}

	// "direct" is CPA's spelling for an explicit direct connection.
	if resp, raw = doJSON(t, fixture.client, http.MethodPost, probeURL, body("https://api.anthropic.com", `,"proxy_url":"direct"`)); resp.StatusCode != http.StatusOK {
		t.Fatalf("direct probe status = %d body %s", resp.StatusCode, raw)
	}
	if calls = forwarded(); len(calls) != 2 || calls[1]["proxy_url"] != "direct" {
		t.Fatalf("forwarded payloads = %#v, want the direct proxy forwarded", calls)
	}

	// A trailing dot names the same host, so it must not slip to the direct transport.
	if resp, raw = doJSON(t, fixture.client, http.MethodPost, probeURL, body("https://api.anthropic.com.", "")); resp.StatusCode != http.StatusOK {
		t.Fatalf("trailing-dot probe status = %d body %s", resp.StatusCode, raw)
	}
	if calls = forwarded(); len(calls) != 3 || calls[2]["url"] != "https://api.anthropic.com./v1/messages" {
		t.Fatalf("forwarded payloads = %#v, want the trailing-dot host routed through CPA", calls)
	}

	// CPA would serve a credentialed or non-default-port origin with its plain
	// Go client, so the console refuses the target instead of forwarding it.
	for _, tc := range []struct {
		name    string
		baseURL string
	}{
		{name: "userinfo", baseURL: "https://user:secret@api.anthropic.com"},
		{name: "non-default port", baseURL: "https://api.anthropic.com:8443"},
	} {
		resp, raw := doJSON(t, fixture.client, http.MethodPost, probeURL, body(tc.baseURL, ""))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s probe status = %d body %s, want 400", tc.name, resp.StatusCode, raw)
		}
	}
	if calls = forwarded(); len(calls) != 3 {
		t.Fatalf("refused targets forwarded %d requests, want none", len(calls)-3)
	}

	// An unusable proxy is refused before any egress, preserving the 400 contract.
	resp, raw = doJSON(t, fixture.client, http.MethodPost, probeURL, body("https://api.anthropic.com", `,"proxy_url":"socks4://127.0.0.1:1080"`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid proxy status = %d body %s, want 400", resp.StatusCode, raw)
	}
	if calls = forwarded(); len(calls) != 3 {
		t.Fatalf("invalid proxy forwarded %d requests, want none", len(calls)-3)
	}
}

func TestPullProviderModelsRoutesAnthropicThroughCPA(t *testing.T) {
	t.Parallel()
	fixture := newProviderTestFixture(t)
	fixture.state.setAPICall(func(payload map[string]any) map[string]any {
		return map[string]any{
			"status_code": http.StatusOK,
			"header":      map[string][]string{"Content-Type": {"application/json"}},
			"body":        `{"data":[{"id":"claude-sonnet-4-6"},{"id":"claude-opus-4-6"}]}`,
		}
	})
	pullURL := fixture.baseURL + "/omc/api/v1/management/providers/pull-models"
	body := func(baseURL, extra string) string {
		return fmt.Sprintf(`{"family":"claude","api_key":"sk-ant-typed","base_url":%q%s}`, baseURL, extra)
	}
	forwarded := func() []map[string]any { return fixture.state.forwardedRequests() }
	models := func(raw []byte) int {
		t.Helper()
		var payload struct {
			Models []string `json:"models"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		return len(payload.Models)
	}

	resp, raw := doJSON(t, fixture.client, http.MethodPost, pullURL, body("https://api.anthropic.com", ""))
	if resp.StatusCode != http.StatusOK || models(raw) != 2 {
		t.Fatalf("pull status = %d body %s, want the model directory", resp.StatusCode, raw)
	}
	calls := forwarded()
	if len(calls) != 1 || calls[0]["url"] != "https://api.anthropic.com/v1/models?limit=1000" {
		t.Fatalf("forwarded payloads = %#v, want the Anthropic model directory", calls)
	}
	if _, present := calls[0]["proxy_url"]; present {
		t.Fatalf("forwarded payload carries proxy_url = %v, want it omitted when unset", calls[0]["proxy_url"])
	}

	if resp, raw = doJSON(t, fixture.client, http.MethodPost, pullURL, body("https://api.anthropic.com", `,"proxy_url":"direct"`)); resp.StatusCode != http.StatusOK {
		t.Fatalf("direct pull status = %d body %s", resp.StatusCode, raw)
	}
	if calls = forwarded(); len(calls) != 2 || calls[1]["proxy_url"] != "direct" {
		t.Fatalf("forwarded payloads = %#v, want the direct proxy forwarded", calls)
	}

	if resp, raw = doJSON(t, fixture.client, http.MethodPost, pullURL, body("https://api.anthropic.com.", "")); resp.StatusCode != http.StatusOK {
		t.Fatalf("trailing-dot pull status = %d body %s", resp.StatusCode, raw)
	}
	if calls = forwarded(); len(calls) != 3 || calls[2]["url"] != "https://api.anthropic.com./v1/models?limit=1000" {
		t.Fatalf("forwarded payloads = %#v, want the trailing-dot host routed through CPA", calls)
	}

	for _, tc := range []struct {
		name    string
		baseURL string
	}{
		{name: "userinfo", baseURL: "https://user:secret@api.anthropic.com"},
		{name: "non-default port", baseURL: "https://api.anthropic.com:8443"},
	} {
		resp, raw := doJSON(t, fixture.client, http.MethodPost, pullURL, body(tc.baseURL, ""))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s pull status = %d body %s, want 400", tc.name, resp.StatusCode, raw)
		}
		var refusal map[string]string
		if err := json.Unmarshal(raw, &refusal); err != nil {
			t.Fatal(err)
		}
		if refusal["code"] != "invalid_model_pull_url" {
			t.Fatalf("%s refusal = %#v, want the model-pull code", tc.name, refusal)
		}
	}

	resp, raw = doJSON(t, fixture.client, http.MethodPost, pullURL, body("https://api.anthropic.com", `,"proxy_url":"socks4://127.0.0.1:1080"`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid proxy status = %d body %s, want 400", resp.StatusCode, raw)
	}
	var refusal map[string]string
	if err := json.Unmarshal(raw, &refusal); err != nil {
		t.Fatal(err)
	}
	if refusal["code"] != "invalid_model_pull_url" {
		t.Fatalf("invalid proxy refusal = %#v, want the model-pull code", refusal)
	}
	if calls = forwarded(); len(calls) != 3 {
		t.Fatalf("refused pulls forwarded %d requests, want none", len(calls)-3)
	}
}

func TestAnthropicProviderEgressFailsClosedWithoutCPA(t *testing.T) {
	t.Parallel()
	// An unconfigured instance is the missing-management-client case: these
	// handlers must answer 503 rather than fall back to a direct Anthropic dial.
	handler := testHandler(t, "/omc")
	server := httptest.NewServer(handler.Router())
	t.Cleanup(server.Close)
	client := signedInClient(t, server.URL+"/omc/api/auth/login", "management-secret")

	for _, tc := range []struct {
		name string
		path string
		body string
	}{
		{
			name: "probe",
			path: "/omc/api/v1/management/providers/probe",
			body: `{"family":"claude","model":"claude-sonnet-4-6","api_key":"sk-ant-typed","base_url":"https://api.anthropic.com"}`,
		},
		{
			name: "pull models",
			path: "/omc/api/v1/management/providers/pull-models",
			body: `{"family":"claude","api_key":"sk-ant-typed","base_url":"https://api.anthropic.com"}`,
		},
	} {
		resp, raw := doJSON(t, client, http.MethodPost, server.URL+tc.path, tc.body)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d body %s, want 503", tc.name, resp.StatusCode, raw)
		}
	}
}

func TestProbeAndPullAnthropicViaCPA(t *testing.T) {
	var seen []map[string]any
	fakeCPA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v8/management/config/config-version" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`8`))
			return
		}
		if r.URL.Path != "/v8/management/requests/api-call" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		seen = append(seen, payload)
		w.Header().Set("Content-Type", "application/json")
		if payload["method"] == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 200,
				"header":      map[string][]string{"Content-Type": {"application/json"}},
				"body":        `{"id":"msg_1","type":"message"}`,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status_code": 200,
			"header":      map[string][]string{"Content-Type": {"application/json"}},
			"body":        `{"data":[{"id":"claude-sonnet-4-6"},{"id":"claude-opus-4-6"}]}`,
		})
	}))
	defer fakeCPA.Close()

	client, err := management.NewClient(fakeCPA.URL, "test-secret", 5*time.Second, false)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	outgoing, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://api.anthropic.com/v1/messages", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	outgoing.Header.Set("Content-Type", "application/json")
	outgoing.Header.Set("x-api-key", "sk-ant-test")
	outgoing.Header.Set("anthropic-version", "2023-06-01")

	status, _, _, err := probeAnthropicViaCPA(context.Background(), client, outgoing, []byte(`{"model":"claude-sonnet-4-6","max_tokens":8}`), "direct")
	if err != nil {
		t.Fatalf("probeAnthropicViaCPA failed: %v", err)
	}
	if status != 200 {
		t.Fatalf("probe status = %d, want 200", status)
	}

	models, err := fetchAnthropicModelsViaCPA(context.Background(), client, "https://api.anthropic.com", "sk-ant-test", "socks5://127.0.0.1:1080", "claude", nil)
	if err != nil {
		t.Fatalf("fetchAnthropicModelsViaCPA failed: %v", err)
	}
	if len(models) != 2 || models[0] != "claude-sonnet-4-6" {
		t.Fatalf("models = %#v, want 2 claude models", models)
	}

	if len(seen) != 2 {
		t.Fatalf("expected 2 CPA api-call requests, got %d", len(seen))
	}
	if seen[0]["url"] != "https://api.anthropic.com/v1/messages" || seen[0]["proxy_url"] != "direct" {
		t.Fatalf("unexpected probe api-call payload: %#v", seen[0])
	}
	if seen[1]["url"] != "https://api.anthropic.com/v1/models?limit=1000" || seen[1]["proxy_url"] != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected pull-models api-call payload: %#v", seen[1])
	}
}
