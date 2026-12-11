package llm_test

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
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// wires describes what differs between the two wire formats in these tests.
var wires = []struct {
	name string
	wire config.Wire
	// authHeader and authPrefix give the header that carries the API key:
	// its value is authPrefix + key.
	authHeader, authPrefix string
	// okStream is a minimal complete SSE stream.
	okStream string
}{
	{
		name: "anthropic", wire: config.WireAnthropic,
		authHeader: "X-Api-Key",
		okStream:   "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
	},
	{
		name: "openai", wire: config.WireOpenAI,
		authHeader: "Authorization", authPrefix: "Bearer ",
		okStream: "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
	},
}

// noRetry is a global retry block that allows no retries.
func noRetry() *config.RetryConfig {
	n := 0
	return &config.RetryConfig{MaxRetries: &n}
}

func wireRequest() common.Request {
	return common.Request{
		Messages:  []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}},
		MaxTokens: 10,
	}
}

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

// okServer answers every request with okStream and records the headers of
// the last request.
func okServer(t *testing.T, okStream string) (*httptest.Server, *http.Header) {
	t.Helper()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(okStream))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

// streamOK sends one request through c and drains the stream.
func streamOK(t *testing.T, c common.Client) {
	t.Helper()
	ch, err := c.Stream(context.Background(), wireRequest())
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	for range ch {
	}
}

func TestWire_HeaderTimeoutFromConfig(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			// The deadline stops the test from hanging if the setting is ignored.
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var count int32
			srv := stallServer(t, false, &count)
			three := 3
			c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m", HeaderTimeoutMs: 50}, "test-key",
				&config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three})
			if err != nil {
				t.Fatal(err)
			}

			_, err = c.Stream(ctx, wireRequest())
			if !errors.Is(err, common.ErrHeaderTimeout) {
				t.Fatalf("err = %v, want ErrHeaderTimeout", err)
			}
			if !strings.Contains(err.Error(), "headerTimeoutMs") {
				t.Errorf("error %q does not name headerTimeoutMs", err)
			}
			if n := atomic.LoadInt32(&count); n != 1 {
				t.Errorf("requests = %d, want 1 (no retry)", n)
			}
		})
	}
}

func TestWire_IdleTimeoutFromConfig(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			// The deadline stops the test from hanging if the setting is ignored.
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var count int32
			srv := stallServer(t, true, &count)
			// Retries are allowed, but an idle timeout is never retried
			// (ADR-010).
			three := 3
			c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m", IdleTimeoutMs: 50}, "test-key",
				&config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three})
			if err != nil {
				t.Fatal(err)
			}

			ch, err := c.Stream(ctx, wireRequest())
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
			if n := atomic.LoadInt32(&count); n != 1 {
				t.Errorf("requests = %d, want 1 (no retry)", n)
			}
		})
	}
}

// cutServer cuts off the response to the first request: it sends 200 OK
// headers for a chunked body, then closes the connection before the body
// ends, like a server that is killed after it sent the headers. Later
// requests get okStream. It counts requests.
func cutServer(t *testing.T, okStream string, count *int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(count, 1) > 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(okStream))
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		_ = buf.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestWire_CutOffBodyEndsEarly checks that a body cut off before it ends is
// reported as a stream that ended early, which is retried, not as a plain
// read error.
func TestWire_CutOffBodyEndsEarly(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			var count int32
			srv := cutServer(t, w.okStream, &count)
			c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, "test-key", noRetry())
			if err != nil {
				t.Fatal(err)
			}
			ch, err := c.Stream(context.Background(), wireRequest())
			if err != nil {
				t.Fatalf("Stream: %v", err)
			}
			var last common.StreamEvent
			for e := range ch {
				last = e
			}
			if last.Kind != common.EventError || !errors.Is(last.Err, common.ErrStreamEndedEarly) || !common.RetryableStreamError(last.Err) {
				t.Fatalf("last event = %+v, want a retryable ErrStreamEndedEarly", last)
			}
		})
	}
}

// TestWire_CutOffBodyRetried checks that the client sends the request again
// when the body is cut off before the first event, and that the caller sees
// only the complete second stream.
func TestWire_CutOffBodyRetried(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			var count int32
			srv := cutServer(t, w.okStream, &count)
			one := 1
			c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, "test-key",
				&config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &one, BaseMs: 1})
			if err != nil {
				t.Fatal(err)
			}
			req := wireRequest()
			var retries []common.RetryInfo
			req.OnRetry = func(i common.RetryInfo) { retries = append(retries, i) }
			ch, err := c.Stream(context.Background(), req)
			if err != nil {
				t.Fatalf("Stream: %v", err)
			}
			var got []common.StreamEvent
			for e := range ch {
				got = append(got, e)
			}
			if len(got) != 1 || got[0].Kind != common.EventTurnDone {
				t.Fatalf("events = %+v, want only the turn done of the second stream", got)
			}
			if n := atomic.LoadInt32(&count); n != 2 || len(retries) != 1 || !errors.Is(retries[0].Err, common.ErrStreamEndedEarly) {
				t.Errorf("requests = %d, retries = %+v; want 2 and one stream-ended-early retry", n, retries)
			}
		})
	}
}

func TestWire_HTTPError(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				http.Error(rw, "unauthorized", http.StatusUnauthorized)
			}))
			defer srv.Close()
			c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, "bad-key", noRetry())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Stream(context.Background(), wireRequest()); err == nil {
				t.Fatal("expected error for 401 response")
			}
		})
	}
}

// TestWire_RequestRetryReplacesClientPolicy checks that Request.Retry
// replaces the client's retry policy for one request, in both directions:
// more retries than the client allows, and none where the client has some.
func TestWire_RequestRetryReplacesClientPolicy(t *testing.T) {
	three := 3
	cases := []struct {
		name         string
		client       *config.RetryConfig
		req          common.RetryPolicy
		wantRequests int32
		wantOK       bool
	}{
		{"request allows more", noRetry(), common.RetryPolicy{Mode: common.RetryModeFixed, MaxRetries: 2, Base: time.Millisecond}, 3, true},
		{"request allows none", &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three, BaseMs: 1}, common.RetryPolicy{}, 1, false},
	}
	for _, w := range wires {
		for _, tc := range cases {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				// Two 503 answers, then a complete stream.
				var count int32
				srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
					if atomic.AddInt32(&count, 1) <= 2 {
						http.Error(rw, "busy", http.StatusServiceUnavailable)
						return
					}
					rw.Header().Set("Content-Type", "text/event-stream")
					_, _ = rw.Write([]byte(w.okStream))
				}))
				defer srv.Close()
				c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, "test-key", tc.client)
				if err != nil {
					t.Fatal(err)
				}
				req := wireRequest()
				req.Retry = &tc.req
				var retries int
				req.OnRetry = func(common.RetryInfo) { retries++ }

				ch, err := c.Stream(context.Background(), req)
				if tc.wantOK {
					if err != nil {
						t.Fatalf("Stream: %v", err)
					}
					var last common.StreamEvent
					for e := range ch {
						last = e
					}
					if last.Kind != common.EventTurnDone {
						t.Errorf("last event = %+v, want EventTurnDone", last)
					}
				} else if err == nil || !strings.Contains(err.Error(), "503") {
					t.Fatalf("err = %v, want the 503 error", err)
				}
				if n := atomic.LoadInt32(&count); n != tc.wantRequests || retries != int(tc.wantRequests)-1 {
					t.Errorf("requests = %d, retries = %d; want %d and %d", n, retries, tc.wantRequests, tc.wantRequests-1)
				}
			})
		}
	}
}

func TestWire_AuthHeader(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			tests := []struct {
				key  string
				want string // "" means the header must be absent
			}{
				{"", ""},
				{"k1", w.authPrefix + "k1"},
			}
			for _, tt := range tests {
				srv, got := okServer(t, w.okStream)
				c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, tt.key, noRetry())
				if err != nil {
					t.Fatal(err)
				}
				streamOK(t, c)
				vals, present := (*got)[w.authHeader]
				if tt.want == "" && present {
					t.Errorf("key %q: %s header sent: %q", tt.key, w.authHeader, vals)
				}
				if tt.want != "" && got.Get(w.authHeader) != tt.want {
					t.Errorf("key %q: %s = %q, want %q", tt.key, w.authHeader, got.Get(w.authHeader), tt.want)
				}
			}
		})
	}
}

func TestWire_CustomHeaders(t *testing.T) {
	for _, w := range wires {
		t.Run(w.name, func(t *testing.T) {
			srv, got := okServer(t, w.okStream)
			c, err := llm.New(config.ModelConfig{
				Wire: w.wire, BaseURL: srv.URL, ModelName: "m",
				Headers: map[string]string{"X-Custom-Header": "myvalue"},
			}, "test-key", noRetry())
			if err != nil {
				t.Fatal(err)
			}
			streamOK(t, c)
			if v := got.Get("X-Custom-Header"); v != "myvalue" {
				t.Errorf("X-Custom-Header: got %q, want myvalue", v)
			}
		})
	}
}
