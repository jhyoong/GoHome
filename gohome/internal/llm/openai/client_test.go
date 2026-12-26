package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func serveFixture(t *testing.T, fixture string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		auth := r.Header.Get("Authorization")
		if auth != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Custom-Header") != "myvalue" {
			http.Error(w, "missing custom header", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}))
}

func TestClientStream_TextFixture(t *testing.T) {
	srv := serveFixture(t, "testdata/simple_text.sse")
	defer srv.Close()

	ep := config.ModelConfig{
		BaseURL:   srv.URL,
		ModelName: "gpt-4o",
		Headers:   map[string]string{"X-Custom-Header": "myvalue"},
	}
	client := New(ep, "test-key", common.RetryPolicy{})

	req := common.Request{
		System:    "You are helpful.",
		Messages:  []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}},
		MaxTokens: 100,
	}

	ch, err := client.Stream(context.Background(), req)
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}

	var textDeltas []string
	var turnDone *common.StreamEvent
	for e := range ch {
		if e.Kind == common.EventError {
			t.Fatalf("stream error event: %v", e.Err)
		}
		if e.Kind == common.EventTextDelta {
			textDeltas = append(textDeltas, e.TextDelta)
		}
		if e.Kind == common.EventTurnDone {
			cp := e
			turnDone = &cp
		}
	}

	expected := []string{"Hello", ", world", "!"}
	if len(textDeltas) != len(expected) {
		t.Errorf("expected %d text deltas, got %d: %v", len(expected), len(textDeltas), textDeltas)
	}
	for i, want := range expected {
		if i < len(textDeltas) && textDeltas[i] != want {
			t.Errorf("delta %d: got %q, want %q", i, textDeltas[i], want)
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
	if turnDone.StopReason != "stop" {
		t.Errorf("StopReason: got %q, want stop", turnDone.StopReason)
	}
	if turnDone.Usage == nil {
		t.Fatal("Usage is nil on TurnDone")
	}
	if turnDone.Usage.InputTokens != 10 {
		t.Errorf("InputTokens: got %d, want 10", turnDone.Usage.InputTokens)
	}
	if turnDone.Usage.OutputTokens != 15 {
		t.Errorf("OutputTokens: got %d, want 15", turnDone.Usage.OutputTokens)
	}
}

func requestBody(t *testing.T, mc config.ModelConfig, mode common.ThinkingMode) map[string]json.RawMessage {
	t.Helper()
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	mc.BaseURL = srv.URL
	mc.ModelName = "m"
	ch, err := New(mc, "", common.RetryPolicy{}).Stream(context.Background(), common.Request{
		Messages:  []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}},
		MaxTokens: 10,
		Thinking:  mode,
	})
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	for range ch {
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode body %q: %v", raw, err)
	}
	return body
}

func TestClientStream_ThinkingOffFlag(t *testing.T) {
	on := config.ModelConfig{ChatTemplateEnableThinking: true}
	body := requestBody(t, on, common.ThinkingModeOff)
	if got := string(body["chat_template_kwargs"]); got != `{"enable_thinking":false}` {
		t.Errorf("thinking off with flag: chat_template_kwargs = %s", got)
	}
	for _, mode := range []common.ThinkingMode{common.ThinkingModeAdaptive, common.ThinkingModeBudget, ""} {
		if got, ok := requestBody(t, on, mode)["chat_template_kwargs"]; ok {
			t.Errorf("thinking %q with flag: chat_template_kwargs sent: %s", mode, got)
		}
	}
	if got, ok := requestBody(t, config.ModelConfig{}, common.ThinkingModeOff)["chat_template_kwargs"]; ok {
		t.Errorf("thinking off without flag: chat_template_kwargs sent: %s", got)
	}
}

func TestClientStream_BaseURLForms(t *testing.T) {
	for in, want := range map[string]string{
		"":     "/chat/completions",
		"/":    "/chat/completions",
		"/v1":  "/v1/chat/completions",
		"/v1/": "/v1/chat/completions",
	} {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Path
			http.Error(w, "stop", http.StatusBadRequest)
		}))
		_, err := New(config.ModelConfig{BaseURL: srv.URL + in}, "", common.RetryPolicy{}).Stream(context.Background(), common.Request{MaxTokens: 1})
		srv.Close()
		if err == nil || got != want {
			t.Errorf("base URL path %q: request path = %q (err %v), want %q", in, got, err, want)
		}
	}
}
