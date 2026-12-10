// Package vision asks a model endpoint whether the configured model
// supports image input. The answer is only used for a warning.
package vision

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const anthropicVersion = "2023-06-01"

// requestTimeout bounds each check request. A variable so tests can shorten it.
var requestTimeout = 5 * time.Second

// answer holds the fields of every response shape the checks understand:
// LiteLLM /model/info, oMLX /v1/models, llama.cpp /props and Ollama /api/show.
type answer struct {
	Data []struct {
		ModelName string `json:"model_name"`
		ID        string `json:"id"`
		ModelType string `json:"model_type"`
		ModelInfo struct {
			SupportsVision bool `json:"supports_vision"`
		} `json:"model_info"`
	} `json:"data"`
	Modalities struct {
		Vision bool `json:"vision"`
	} `json:"modalities"`
	Capabilities []string `json:"capabilities"`
}

func (a answer) supportsVision(model string) bool {
	if a.Modalities.Vision || slices.Contains(a.Capabilities, "vision") {
		return true
	}
	for _, d := range a.Data {
		if d.ModelName == model && d.ModelInfo.SupportsVision {
			return true
		}
		if d.ID == model && d.ModelType == "vlm" {
			return true
		}
	}
	return false
}

// maxBody caps how much of an answer is read. LiteLLM's /model/info lists
// every model and can pass 1 MiB.
const maxBody = 8 << 20

type candidate struct {
	method, url string
	body        []byte
}

// Detect reports whether the endpoint says the model supports vision. It
// tries known server APIs in turn and stops at the first positive answer.
// Errors are logged at debug level and count as "not detected".
func Detect(ctx context.Context, hc *http.Client, mc config.ModelConfig, apiKey string) bool {
	for _, c := range candidates(mc) {
		if ctx.Err() != nil {
			return false
		}
		a, err := fetch(ctx, hc, mc, apiKey, c)
		if err != nil {
			slog.Debug("vision check failed", "url", c.url, "err", err)
			continue
		}
		if a.supportsVision(mc.ModelName) {
			return true
		}
	}
	return false
}

func candidates(mc config.ModelConfig) []candidate {
	base := strings.TrimRight(mc.BaseURL, "/")
	root := base
	if u, err := url.Parse(base); err == nil && u.Scheme != "" && u.Host != "" {
		root = u.Scheme + "://" + u.Host
	}
	models := base + "/models"
	if mc.Wire == config.WireAnthropic {
		// The Anthropic client adds /v1 itself, but a base URL may already
		// end in it.
		models = strings.TrimSuffix(base, "/v1") + "/v1/models"
	}
	showBody, _ := json.Marshal(map[string]string{"model": mc.ModelName})
	all := []candidate{
		{method: http.MethodGet, url: base + "/model/info"},
		{method: http.MethodGet, url: root + "/model/info"},
		{method: http.MethodGet, url: models},
		{method: http.MethodGet, url: root + "/props"},
		{method: http.MethodPost, url: root + "/api/show", body: showBody},
	}
	var out []candidate
	for _, c := range all {
		if !slices.ContainsFunc(out, func(o candidate) bool { return o.method == c.method && o.url == c.url }) {
			out = append(out, c)
		}
	}
	return out
}

func fetch(ctx context.Context, hc *http.Client, mc config.ModelConfig, apiKey string, c candidate) (answer, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var body io.Reader
	if c.body != nil {
		body = bytes.NewReader(c.body)
	}
	req, err := http.NewRequestWithContext(ctx, c.method, c.url, body)
	if err != nil {
		return answer{}, err
	}
	if c.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Anthropic-Version", anthropicVersion)
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("X-API-Key", apiKey)
	}
	for k, v := range mc.Headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return answer{}, &statusError{resp.StatusCode}
	}
	var a answer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&a); err != nil {
		return answer{}, err
	}
	return a, nil
}

type statusError struct{ code int }

func (e *statusError) Error() string { return "status " + http.StatusText(e.code) }
