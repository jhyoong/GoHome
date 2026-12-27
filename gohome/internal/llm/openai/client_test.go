package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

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
