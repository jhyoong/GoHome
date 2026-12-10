package vision

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const (
	liteLLMBody = `{"data":[{"model_name":"Studio-General","litellm_params":{},"model_info":{"supports_vision":true,"max_tokens":200000}}]}`
	omlxBody    = `{"object":"list","data":[{"id":"Studio-General","object":"model","owned_by":"omlx","model_type":"vlm","max_model_len":200000},{"id":"Studio-Speech","model_type":"audio_tts"}]}`
)

// serve returns a server that answers the given "METHOD path" keys with 200
// and the body; everything else is 404.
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

func TestDetect_LiteLLMModelInfo(t *testing.T) {
	srv := serve(t, map[string]string{"GET /v1/model/info": liteLLMBody})
	if !detect(srv, config.WireOpenAI, "/v1", "Studio-General") {
		t.Fatal("want vision detected")
	}
}

func TestDetect_LiteLLMOtherModel(t *testing.T) {
	srv := serve(t, map[string]string{"GET /v1/model/info": liteLLMBody})
	if detect(srv, config.WireOpenAI, "/v1", "Other") {
		t.Fatal("want not detected for another model")
	}
}

func TestDetect_OMLXModelType(t *testing.T) {
	srv := serve(t, map[string]string{"GET /v1/models": omlxBody})
	if !detect(srv, config.WireOpenAI, "/v1", "Studio-General") {
		t.Error("openai wire: want vision detected")
	}
	if !detect(srv, config.WireAnthropic, "", "Studio-General") {
		t.Error("anthropic wire: want vision detected")
	}
	if detect(srv, config.WireOpenAI, "/v1", "Studio-Speech") {
		t.Error("tts model: want not detected")
	}
}

func TestDetect_LlamaCppProps(t *testing.T) {
	srv := serve(t, map[string]string{"GET /props": `{"modalities":{"vision":true}}`})
	if !detect(srv, config.WireOpenAI, "/v1", "m") {
		t.Fatal("want vision detected")
	}
}

func TestDetect_OllamaShow(t *testing.T) {
	srv := serve(t, map[string]string{"POST /api/show": `{"capabilities":["completion","vision"]}`})
	if !detect(srv, config.WireOpenAI, "/v1", "m") {
		t.Fatal("want vision detected")
	}
}

func TestDetect_NothingFound(t *testing.T) {
	srv := serve(t, nil)
	if detect(srv, config.WireOpenAI, "/v1", "m") {
		t.Fatal("want not detected")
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
