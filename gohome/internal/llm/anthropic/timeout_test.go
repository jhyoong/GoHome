package anthropic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// stallServer counts requests. With headers set it sends 200 OK headers
// before it stalls; otherwise it stalls before sending headers. It stalls
// until the client goes away or the test ends.
func stallServer(t *testing.T, headers bool, count *int32) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(count, 1)
		if headers {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	return srv
}

func timeoutRequest() common.Request {
	return common.Request{
		Messages:  []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}},
		MaxTokens: 10,
	}
}

func TestClientStream_HeaderTimeoutFromConfig(t *testing.T) {
	// The deadline stops the test from hanging if the setting is ignored.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var count int32
	srv := stallServer(t, false, &count)
	c := New(config.ModelConfig{BaseURL: srv.URL, ModelName: "m", HeaderTimeoutMs: 50}, "test-key",
		common.RetryPolicy{Mode: common.RetryModeFixed, MaxRetries: 3})

	_, err := c.Stream(ctx, timeoutRequest())
	if !errors.Is(err, common.ErrHeaderTimeout) {
		t.Fatalf("err = %v, want ErrHeaderTimeout", err)
	}
	if !strings.Contains(err.Error(), "headerTimeoutMs") {
		t.Errorf("error %q does not name headerTimeoutMs", err)
	}
	if n := atomic.LoadInt32(&count); n != 1 {
		t.Errorf("requests = %d, want 1 (no retry)", n)
	}
}

func TestClientStream_IdleTimeoutFromConfig(t *testing.T) {
	// The deadline stops the test from hanging if the setting is ignored.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var count int32
	srv := stallServer(t, true, &count)
	c := New(config.ModelConfig{BaseURL: srv.URL, ModelName: "m", IdleTimeoutMs: 50}, "test-key", common.RetryPolicy{})

	ch, err := c.Stream(ctx, timeoutRequest())
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	var last common.StreamEvent
	for e := range ch {
		last = e
	}
	if last.Kind != common.EventError || !strings.Contains(last.Err.Error(), "idleTimeoutMs") {
		t.Fatalf("last event = %+v, want an idle timeout error naming idleTimeoutMs", last)
	}
}
