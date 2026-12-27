package vision

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const (
	liteLLMBody = `{"data":[{"model_name":"Studio-General","litellm_params":{},"model_info":{"supports_vision":true,"max_tokens":200000}}]}`
	omlxBody    = `{"object":"list","data":[{"id":"Studio-General","object":"model","owned_by":"omlx","model_type":"vlm","max_model_len":200000},{"id":"Studio-Speech","model_type":"audio_tts"}]}`
)

func serve(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := routes[r.Method+" "+r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func detect(srv *httptest.Server, wire config.Wire, suffix, model string) bool {
	mc := config.ModelConfig{Wire: wire, BaseURL: srv.URL + suffix, ModelName: model}
	return Detect(context.Background(), srv.Client(), mc, "")
}

func TestDetect(t *testing.T) {
	const general = "Studio-General"
	for _, c := range []struct {
		name        string
		route, body string
		wire        config.Wire
		suffix      string
		model       string
		want        bool
	}{
		{"LiteLLM model info", "GET /v1/model/info", liteLLMBody, config.WireOpenAI, "/v1", general, true},
		{"LiteLLM, another model", "GET /v1/model/info", liteLLMBody, config.WireOpenAI, "/v1", "Other", false},
		{"oMLX model type", "GET /v1/models", omlxBody, config.WireOpenAI, "/v1", general, true},
		{"oMLX, anthropic wire", "GET /v1/models", omlxBody, config.WireAnthropic, "", general, true},
		{"oMLX, speech model", "GET /v1/models", omlxBody, config.WireOpenAI, "/v1", "Studio-Speech", false},
		{"llama.cpp props", "GET /props", `{"modalities":{"vision":true}}`, config.WireOpenAI, "/v1", "m", true},
		{"Ollama show", "POST /api/show", `{"capabilities":["completion","vision"]}`, config.WireOpenAI, "/v1", "m", true},
		{"nothing found", "", "", config.WireOpenAI, "/v1", "m", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := serve(t, map[string]string{c.route: c.body})
			if got := detect(srv, c.wire, c.suffix, c.model); got != c.want {
				t.Errorf("Detect = %v, want %v", got, c.want)
			}
		})
	}
}

func TestDetect_SendsAuth(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		http.NotFound(w, r)
	}))
	defer srv.Close()
	mc := config.ModelConfig{Wire: config.WireAnthropic, BaseURL: srv.URL, ModelName: "m", Headers: map[string]string{"X-Custom": "yes"}}
	Detect(context.Background(), srv.Client(), mc, "k")
	if got.Get("Authorization") != "Bearer k" || got.Get("X-API-Key") != "k" || got.Get("X-Custom") != "yes" || got.Get("Anthropic-Version") == "" {
		t.Fatalf("headers = %v", got)
	}
}

func TestDetect_Timeout(t *testing.T) {
	old := requestTimeout
	requestTimeout = 50 * time.Millisecond
	defer func() { requestTimeout = old }()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	if detect(srv, config.WireOpenAI, "/v1", "m") {
		t.Fatal("want not detected")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestCandidates_AnthropicBaseWithV1(t *testing.T) {
	for _, base := range []string{"http://h:4000/v1", "http://h:4000/v1/"} {
		mc := config.ModelConfig{Wire: config.WireAnthropic, BaseURL: base, ModelName: "m"}
		var urls []string
		for _, c := range candidates(mc) {
			urls = append(urls, c.url)
			if strings.Contains(c.url, "/v1/v1") {
				t.Errorf("base %s: candidate %s repeats /v1", base, c.url)
			}
		}
		if !slices.Contains(urls, "http://h:4000/v1/models") {
			t.Errorf("base %s: candidates %v, want http://h:4000/v1/models", base, urls)
		}
	}
}

func TestDetect_LargeBody(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"data":[`)
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&sb, `{"model_name":"other-%d","model_info":{"supports_vision":false,"padding":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}},`, i)
	}
	sb.WriteString(`{"model_name":"Studio-General","model_info":{"supports_vision":true}}]}`)
	if sb.Len() <= 1<<20 {
		t.Fatalf("body is %d bytes, want over 1 MiB", sb.Len())
	}
	srv := serve(t, map[string]string{"GET /model/info": sb.String()})
	if !detect(srv, config.WireOpenAI, "/v1", "Studio-General") {
		t.Error("want vision detected in a body over 1 MiB")
	}
}
