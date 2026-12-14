package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/oh-my-cpa/oh-my-cpa/internal/cpa/management"
)

// isAnthropicProviderHost reports whether a provider target points at
// Anthropic's official origins, which must always egress through CPA so they
// inherit CPA's proxy settings and Claude Code uTLS fingerprint. A trailing dot
// names the same host, so it is matched too rather than escaping to the direct
// transport.
func isAnthropicProviderHost(parsed *url.URL) bool {
	if parsed == nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	return host == "api.anthropic.com" || host == "platform.claude.com"
}

// validateAnthropicProviderURL refuses a target CPA would not serve with its
// Claude transport. CPA treats an origin as Anthropic only when it is https,
// carries no credentials and uses the default port, so a looser match here would
// hand the request to CPA's plain Go client instead: the console fails closed
// rather than silently losing the Claude fingerprint.
func validateAnthropicProviderURL(parsed *url.URL) error {
	if parsed == nil {
		return errors.New("provider URL is required")
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return errors.New("provider URL must use HTTPS")
	}
	if parsed.User != nil {
		return errors.New("provider URL must not carry credentials")
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return errors.New("provider URL must use port 443")
	}
	return nil
}

func flattenSingleHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vals := range h {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	return out
}

func firstHeaderValueCI(headers map[string][]string, name string) string {
	for k, vals := range headers {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func probeAnthropicViaCPA(ctx context.Context, client *management.Client, outgoing *http.Request, payload []byte, proxyURL string) (int, string, []byte, error) {
	resp, err := client.ApiCall(ctx, management.ApiCallRequest{
		Method:   outgoing.Method,
		URL:      outgoing.URL.String(),
		ProxyURL: strings.TrimSpace(proxyURL),
		Header:   flattenSingleHeaders(outgoing.Header),
		Data:     string(payload),
	})
	if err != nil {
		return 0, "", nil, err
	}
	bodyBytes, err := resp.NormalizedBody()
	if err != nil {
		bodyBytes = bytes.TrimSpace(resp.Body)
	}
	return resp.StatusCode, firstHeaderValueCI(resp.Header, "Content-Type"), bodyBytes, nil
}

func fetchAnthropicModelsViaCPA(ctx context.Context, client *management.Client, rawBaseURL, apiKey, proxyStr, family string, customHeaders map[string]string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	parsed, err := url.Parse(rawBaseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidModelPullURL, err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return nil, fmt.Errorf("%w: base URL must use HTTPS", errInvalidModelPullURL)
	}

	trimmed := strings.TrimRight(rawBaseURL, "/")
	protocol := pullProtocol(family)
	targets := modelDirectoryTargets(family, trimmed)
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: base URL is required", errInvalidModelPullURL)
	}

	var unreachable error
	for _, target := range targets {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		setModelPullAuthHeaders(req, apiKey, protocol)
		for k, v := range customHeaders {
			req.Header.Set(k, v)
		}

		resp, err := client.ApiCall(ctx, management.ApiCallRequest{
			Method:   http.MethodGet,
			URL:      target,
			ProxyURL: strings.TrimSpace(proxyStr),
			Header:   flattenSingleHeaders(req.Header),
		})
		if err != nil {
			return nil, err
		}

		bodyBytes, normErr := resp.NormalizedBody()
		if normErr != nil {
			bodyBytes = bytes.TrimSpace(resp.Body)
		}
		if resp.StatusCode == http.StatusOK {
			return parseModelsResponse(bytes.NewReader(bodyBytes))
		}
		snippet := string(bodyBytes)
		if len(snippet) > 512 {
			snippet = snippet[:512]
		}
		unreachable = fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(snippet))
		if resp.StatusCode != http.StatusNotFound {
			return nil, unreachable
		}
	}
	return nil, unreachable
}

func formatProbeFailureReason(statusCode int, contentType string, snippet []byte, secrets []string, redactJSON func([]byte, ...string) ([]byte, error)) string {
	reason := http.StatusText(statusCode)
	if len(snippet) > probeMaxErrorSnippet {
		return reason + " (response unavailable or too large)"
	}
	if json.Valid(snippet) {
		if safe, err := redactJSON(snippet, secrets...); err == nil {
			return string(safe)
		}
	} else if !strings.Contains(strings.ToLower(contentType), "json") && !strings.HasPrefix(strings.TrimSpace(string(snippet)), "{") && !strings.HasPrefix(strings.TrimSpace(string(snippet)), "[") {
		if text := strings.TrimSpace(string(snippet)); text != "" {
			return text
		}
	}
	return reason
}
