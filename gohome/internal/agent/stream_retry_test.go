package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/anthropic"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
)

// okEvents is a complete one-text turn.
var okEvents = []common.StreamEvent{
	{Kind: common.EventTextDelta, TextDelta: "ok"},
	{Kind: common.EventTurnDone, StopReason: "end_turn"},
}

var errOverloadedBusy = fmt.Errorf("%w: busy", common.ErrOverloaded)

// TestTurn_LeavesStreamRetriesToClient checks that Turn sends one request
// and shows the error once when a stream fails before any content: retries
// of early failures are the client's job (common.StreamRequest).
func TestTurn_LeavesStreamRetriesToClient(t *testing.T) {
	cases := []struct {
		name    string
		first   []common.StreamEvent
		wantErr error
	}{
		{"closed with no events", []common.StreamEvent{}, common.ErrStreamEndedEarly},
		{"overloaded", []common.StreamEvent{{Kind: common.EventError, Err: errOverloadedBusy}}, common.ErrOverloaded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{tc.first, okEvents}, Retry: common.RetryPolicy{MaxRetries: 3}}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)

			if _, _, err := a.Turn(context.Background(), sess); !errors.Is(err, tc.wantErr) || len(client.Requests()) != 1 {
				t.Fatalf("err=%v calls=%d, want %v after 1 call", err, len(client.Requests()), tc.wantErr)
			}
			if n := fe.count(EventError); n != 1 {
				t.Errorf("error events = %d, want 1", n)
			}
		})
	}
}

// retryServer serves first on the first request and the fixture file on
// every later one. It counts requests.
func retryServer(t *testing.T, first, fixture string, count *int32) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if atomic.AddInt32(count, 1) == 1 {
			_, _ = w.Write([]byte(first))
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestCompact_EarlyStreamFailureRetried runs compaction through a real
// client against a server whose first stream ends before any content. The
// request is retried with a retry notice, and the summary is applied.
func TestCompact_EarlyStreamFailureRetried(t *testing.T) {
	policy := common.RetryPolicy{Mode: common.RetryModeFixed, MaxRetries: 1, Base: time.Millisecond}
	var count int32
	srv := retryServer(t, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1}}}\n\n",
		"../llm/anthropic/testdata/simple_text.sse", &count)
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, anthropic.New(config.ModelConfig{BaseURL: srv.URL, ModelName: "m"}, "k", policy), fe)
	sess.History = chat("first", "reply", strings.Repeat("s", 40), strings.Repeat("r", 40), "third", "reply3", "fourth", "reply4")

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if n := atomic.LoadInt32(&count); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
	notices := fe.notices()
	if len(notices) != 1 || !strings.HasPrefix(notices[0], "Retry 1/1 in ") {
		t.Errorf("notices = %q, want one retry notice", notices)
	}
	if fe.count(EventCompacted) != 1 || len(sess.History) != 7 {
		t.Errorf("compacted events = %d, history = %d messages; want 1 and 7", fe.count(EventCompacted), len(sess.History))
	}
}

// TestTurn_EarlyStreamFailureRetriedOnBothWires runs real wire clients
// against a server whose first stream fails before any content.
func TestTurn_EarlyStreamFailureRetriedOnBothWires(t *testing.T) {
	policy := common.RetryPolicy{Mode: common.RetryModeFixed, MaxRetries: 1, Base: time.Millisecond}
	cases := []struct {
		name, first, fixture string
		client               func(url string) common.Client
	}{
		{
			name:    "anthropic ended early",
			first:   "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1}}}\n\n",
			fixture: "../llm/anthropic/testdata/simple_text.sse",
			client: func(url string) common.Client {
				return anthropic.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "k", policy)
			},
		},
		{
			name:    "anthropic api_error",
			first:   "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"boom\"}}\n\n",
			fixture: "../llm/anthropic/testdata/simple_text.sse",
			client: func(url string) common.Client {
				return anthropic.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "k", policy)
			},
		},
		{
			name:    "openai ended early",
			first:   "",
			fixture: "../llm/openai/testdata/simple_text.sse",
			client: func(url string) common.Client {
				return openai.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "test-key", policy)
			},
		},
		{
			name:    "openai server_error",
			first:   "data: {\"error\":{\"message\":\"busy\",\"type\":\"server_error\"}}\n\n",
			fixture: "../llm/openai/testdata/simple_text.sse",
			client: func(url string) common.Client {
				return openai.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "test-key", policy)
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var count int32
			srv := retryServer(t, c.first, c.fixture, &count)
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, c.client(srv.URL), fe)

			if _, _, err := a.Turn(context.Background(), sess); err != nil {
				t.Fatalf("Turn: %v", err)
			}
			if n := atomic.LoadInt32(&count); n != 2 {
				t.Errorf("requests = %d, want 2", n)
			}
			notices := fe.notices()
			if len(notices) != 1 || !strings.HasPrefix(notices[0], "Retry 1/1 in ") {
				t.Errorf("notices = %q, want one retry notice", notices)
			}
			if len(sess.History) != 1 {
				t.Errorf("history = %d messages, want 1", len(sess.History))
			}
		})
	}
}
