package anthropic

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			http.Error(w, "not found", http.StatusNotFound)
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
		ModelName: "claude-3-5-haiku-20241022",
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

	if len(textDeltas) != 3 {
		t.Errorf("expected 3 text deltas, got %d: %v", len(textDeltas), textDeltas)
	}
	expected := []string{"Hello", ", world", "!"}
	for i, d := range expected {
		if i < len(textDeltas) && textDeltas[i] != d {
			t.Errorf("delta %d: got %q, want %q", i, textDeltas[i], d)
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
	if turnDone.StopReason != "end_turn" {
		t.Errorf("StopReason: got %q, want end_turn", turnDone.StopReason)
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

func TestClientStream_PromptCacheSetting(t *testing.T) {
	for _, on := range []bool{false, true} {
		var got []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = io.ReadAll(r.Body)
			http.Error(w, "stop", http.StatusBadRequest)
		}))
		client := New(config.ModelConfig{BaseURL: srv.URL, ModelName: "m", PromptCache: on}, "k", common.RetryPolicy{})
		req := common.Request{
			System:    "sys",
			Messages:  []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}},
			MaxTokens: 100,
		}
		if ch, err := client.Stream(context.Background(), req); err == nil {
			for range ch {
			}
		}
		srv.Close()
		if has := strings.Contains(string(got), "cache_control"); has != on {
			t.Errorf("promptCache=%v: cache_control present=%v in %s", on, has, got)
		}
	}
}

func TestClientStream_BaseURLForms(t *testing.T) {
	for in, want := range map[string]string{
		"":           "/v1/messages",
		"/":          "/v1/messages",
		"/v1":        "/v1/messages",
		"/v1/":       "/v1/messages",
		"/proxy":     "/proxy/v1/messages",
		"/proxy/v1/": "/proxy/v1/messages",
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
