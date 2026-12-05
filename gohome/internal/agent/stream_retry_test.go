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
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
)

// okEvents is a complete one-text turn.
var okEvents = []common.StreamEvent{
	{Kind: common.EventTextDelta, TextDelta: "ok"},
	{Kind: common.EventTurnDone, StopReason: "end_turn"},
}

func TestTurn_EarlyStreamFailuresRetried(t *testing.T) {
	cases := map[string][]common.StreamEvent{
		"ended early event":     {{Kind: common.EventError, Err: common.ErrStreamEndedEarly}},
		"closed with no events": {},
		"transient error":       {{Kind: common.EventError, Err: common.Transient(errors.New("api_error"))}},
	}
	for name, first := range cases {
		t.Run(name, func(t *testing.T) {
			client := &fakeClient{sequences: [][]common.StreamEvent{first, okEvents}, retry: fixedRetry(1, 0)}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)

			stop, _, err := a.Turn(context.Background(), sess)
			if err != nil || stop != "end_turn" || client.callCount != 2 {
				t.Fatalf("stop=%q err=%v calls=%d, want end_turn after 2 calls", stop, err, client.callCount)
			}
			if n, _ := countErrorEvents(fe); n != 0 {
				t.Errorf("retried error was shown %d times", n)
			}
		})
	}
}

func TestTurn_EarlyStreamFailureAfterContentNotRetried(t *testing.T) {
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{
			{Kind: common.EventTextDelta, TextDelta: "partial"},
			{Kind: common.EventError, Err: common.Transient(errors.New("api_error"))},
		},
		okEvents,
	}, retry: fixedRetry(1, 0)}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, _, err := a.Turn(context.Background(), sess); !errors.Is(err, common.ErrTransient) || client.callCount != 1 {
		t.Fatalf("err=%v calls=%d, want ErrTransient after 1 call", err, client.callCount)
	}
}

func TestTurn_ClosedAfterContentNotRetried(t *testing.T) {
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "partial"}},
		okEvents,
	}, retry: fixedRetry(1, 0)}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, _, err := a.Turn(context.Background(), sess); !errors.Is(err, common.ErrStreamEndedEarly) || client.callCount != 1 {
		t.Fatalf("err=%v calls=%d, want ErrStreamEndedEarly after 1 call", err, client.callCount)
	}
}

func TestTurn_IdleTimeoutNotRetried(t *testing.T) {
	idle := fmt.Errorf("anthropic: %w: no data received for 5m0s", common.ErrStreamIdle)
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{{Kind: common.EventError, Err: idle}},
		okEvents,
	}, retry: fixedRetry(3, 0)}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, _, err := a.Turn(context.Background(), sess); !errors.Is(err, common.ErrStreamIdle) || client.callCount != 1 {
		t.Fatalf("err=%v calls=%d, want ErrStreamIdle after 1 call", err, client.callCount)
	}
}

func TestTurn_ClosedEarlyRetriesExhausted(t *testing.T) {
	client := &fakeClient{sequences: [][]common.StreamEvent{{}, {}}, retry: fixedRetry(1, 0)}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	if _, _, err := a.Turn(context.Background(), sess); !errors.Is(err, common.ErrStreamEndedEarly) || client.callCount != 2 {
		t.Fatalf("err=%v calls=%d, want ErrStreamEndedEarly after 2 calls", err, client.callCount)
	}
	if n, _ := countErrorEvents(fe); n != 1 {
		t.Errorf("error events = %d, want 1", n)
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
			var notices []string
			for _, ev := range fe.events {
				if ev.Kind == EventNotice {
					notices = append(notices, ev.Notice)
				}
			}
			if len(notices) != 1 || !strings.HasPrefix(notices[0], "Retry 1/1 in ") {
				t.Errorf("notices = %q, want one retry notice", notices)
			}
			if len(sess.History) != 1 {
				t.Errorf("history = %d messages, want 1", len(sess.History))
			}
		})
	}
}
