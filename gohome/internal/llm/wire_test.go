package llm_test

import (
	"context"
	"errors"
	"fmt"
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

var wires = []struct {
	name                   string
	wire                   config.Wire
	authHeader, authPrefix string
	okStream               string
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
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var count int32
			srv := stallServer(t, true, &count)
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

func TestWire_RequestRetryReplacesClientPolicy(t *testing.T) {
	zero, three := 0, 3
	cases := []struct {
		name         string
		client       *config.RetryConfig
		req          int
		wantRequests int32
		wantOK       bool
	}{
		{"request allows more", &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &zero, BaseMs: 1}, 2, 3, true},
		{"request allows none", &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three, BaseMs: 1}, 0, 1, false},
	}
	for _, w := range wires {
		for _, tc := range cases {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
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
				req.MaxRetries = &tc.req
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
				want string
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

func replyServer(t *testing.T, contentType, body string, count *int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(count, 1)
		w.Header()["Content-Type"] = nil
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func lastEvent(t *testing.T, w config.Wire, url string) common.StreamEvent {
	t.Helper()
	three := 3
	c, err := llm.New(config.ModelConfig{
		Wire: w, BaseURL: url, ModelName: "m",
		Headers: map[string]string{"X-Custom": "custom-secret"},
	}, "sk-secret", &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three, BaseMs: 1})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := c.Stream(context.Background(), wireRequest())
	if err != nil {
		return common.StreamEvent{Kind: common.EventError, Err: err}
	}
	var last common.StreamEvent
	for e := range ch {
		last = e
	}
	return last
}

func TestWire_ReplyThatIsNotAStream(t *testing.T) {
	cases := []struct {
		name, contentType, body, want string
	}{
		{"login page", "text/html", "<html>\n  <title>Log in</title>\r\n</html>\n", `the reply is not an event stream (content type "text/html"): <html> <title>Log in</title> </html>`},
		{"json completion", "application/json", `{"choices":[{"message":{"content":"hi"}}]}`, `the reply is not an event stream (content type "application/json"): {"choices":[{"message":{"content":"hi"}}]}`},
		{"wrong content type", "text/event-stream", "busy", `the reply is not an event stream (content type "text/event-stream"): busy`},
		{"no content type", "", "busy", `the reply is not an event stream (content type ""): busy`},
		{"cut at a rune", "text/plain", strings.Repeat("a", 199) + "é and more", `the reply is not an event stream (content type "text/plain"): ` + strings.Repeat("a", 199)},
		{"login page with css", "text/html", "<html><style>\n:root {\n  color: red\n}\n</style></html>\n", `the reply is not an event stream (content type "text/html"): <html><style> :root { color: red } </style></html>`},
		{"text after white space", "text/plain", strings.Repeat(" ", 5000) + "\n" + strings.Repeat(" ", 5000) + "busy", `the reply is not an event stream (content type "text/plain"): busy`},
		{"control characters", "text/plain", "a\x1b[2Jb\x1b]0;title\x07c\u202ed\u009be\xfff", `the reply is not an event stream (content type "text/plain"): a[2Jb]0;titlecdef`},
	}
	for _, w := range wires {
		for _, tc := range cases {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, tc.contentType, tc.body, &count).URL)
				if n := atomic.LoadInt32(&count); n != 1 {
					t.Errorf("requests = %d, want 1 (no retry)", n)
				}
				if last.Kind != common.EventError {
					t.Fatalf("last event = %+v, want an error", last)
				}
				got := last.Err.Error()
				if want := w.name + ": " + tc.want; got != want {
					t.Errorf("error = %q\nwant    %q", got, want)
				}
				for _, secret := range []string{"sk-secret", "custom-secret"} {
					if strings.Contains(got, secret) {
						t.Errorf("error %q holds a request header", got)
					}
				}
			})
		}
	}
}

func TestWire_LoginPageWithDataLineIsNotRetried(t *testing.T) {
	const page = "<html><script>\ndata: {\n  a: 1 }\n\n</script></html>\n"
	for _, w := range wires {
		for _, contentType := range []string{"text/html", "Text/HTML; charset=utf-8", "text/event-stream"} {
			t.Run(w.name+"/"+contentType, func(t *testing.T) {
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, contentType, page, &count).URL)
				if n := atomic.LoadInt32(&count); n != 1 {
					t.Errorf("requests = %d, want 1 (no retry)", n)
				}
				want := fmt.Sprintf(`the reply is not an event stream (content type %q): <html><script> data:`, contentType)
				if last.Kind != common.EventError || !strings.Contains(last.Err.Error(), want) {
					t.Errorf("last event = %+v, want an error with %s", last, want)
				}
			})
		}
	}
}

func TestWire_StreamWithAnHTMLContentTypeIsRead(t *testing.T) {
	for _, w := range wires {
		if w.name != "openai" {
			continue
		}
		var count int32
		body := "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		if last := lastEvent(t, w.wire, replyServer(t, "text/html; charset=utf-8", body, &count).URL); last.Kind != common.EventTurnDone {
			t.Errorf("last event = %+v, want turn_done", last)
		}
	}
}

func TestWire_ServerStopReasonIsNotAGohomeWord(t *testing.T) {
	for _, w := range wires {
		for _, reason := range []string{"error", "cancelled"} {
			t.Run(w.name+"/"+reason, func(t *testing.T) {
				body := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", reason)
				if w.wire == config.WireAnthropic {
					body = fmt.Sprintf("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":%q}}\n\ndata: {\"type\":\"message_stop\"}\n\n", reason)
				}
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, "text/event-stream", body, &count).URL)
				if last.Kind != common.EventTurnDone || last.StopReason != "server_"+reason {
					t.Errorf("last event = %+v, want stop reason server_%s", last, reason)
				}
			})
		}
	}
}

func TestWire_StreamWithWrongContentType(t *testing.T) {
	for _, w := range wires {
		for _, contentType := range []string{"", "text/plain", "application/json"} {
			t.Run(w.name+"/"+contentType, func(t *testing.T) {
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, contentType, w.okStream, &count).URL)
				if last.Kind != common.EventTurnDone {
					t.Errorf("last event = %+v, want EventTurnDone", last)
				}
			})
		}
	}
}

func TestWire_StreamThatEndsEarlyIsRetried(t *testing.T) {
	for _, w := range wires {
		for name, body := range map[string]string{
			"empty":           "",
			"only comments":   ": keep-alive\n\n: keep-alive\n\n",
			"id and retry":    "retry: 3000\nid: 1\n\n: keep-alive\n\n",
			"only spaces":     strings.Repeat(" ", 5000) + "\n",
			"a frame":         "event: ping\ndata: {}\n\n",
			"half a frame":    "data: {\"ch",
			"text then frame": "warming up\n\nevent: ping\ndata: {}\n\n",
		} {
			t.Run(w.name+"/"+name, func(t *testing.T) {
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, "text/event-stream", body, &count).URL)
				if last.Kind != common.EventError || !errors.Is(last.Err, common.ErrStreamEndedEarly) {
					t.Errorf("last event = %+v, want ErrStreamEndedEarly", last)
				}
				if n := atomic.LoadInt32(&count); n != 4 {
					t.Errorf("requests = %d, want 4", n)
				}
			})
		}
	}
}

func TestWire_EndlessReplyThatIsNotAStream(t *testing.T) {
	for name, piece := range map[string]string{
		"lines":        "not a stream\n",
		"no line end":  strings.Repeat("x", 1000),
		"after a text": "text\n: comment\n",
	} {
		for _, w := range wires {
			t.Run(w.name+"/"+name, func(t *testing.T) {
				var count int32
				closed := make(chan struct{}, 8)
				srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&count, 1)
					defer func() { closed <- struct{}{} }()
					for sent := 0; sent < 64<<10; sent += len(piece) {
						_, _ = rw.Write([]byte(piece))
					}
					rw.(http.Flusher).Flush()
					<-r.Context().Done()
				}))
				defer srv.Close()
				defer srv.CloseClientConnections()

				got := make(chan common.StreamEvent, 1)
				go func() { got <- lastEvent(t, w.wire, srv.URL) }()
				select {
				case last := <-got:
					if last.Kind != common.EventError || !strings.Contains(last.Err.Error(), "the reply is not an event stream") {
						t.Errorf("last event = %+v, want the not a stream error", last)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("still reading a body that is not a stream")
				}
				select {
				case <-closed:
				case <-time.After(5 * time.Second):
					t.Error("the body was not closed")
				}
				if n := atomic.LoadInt32(&count); n != 1 {
					t.Errorf("requests = %d, want 1", n)
				}
			})
		}
	}
}

func TestWire_RequestsForAnOddEnding(t *testing.T) {
	const (
		oaText      = `data: {"choices":[{"delta":{"content":"hi"}}]}` + "\n\n"
		oaReasoning = `data: {"choices":[{"delta":{"reasoning_content":"hm"}}]}` + "\n\n"
		oaCall      = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"shell","arguments":""}}]}}]}` + "\n\n"
		oaHalf      = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"a\":"}}]}}]}` + "\n\n"
		oaRest      = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]}}]}` + "\n\n"
		oaDone      = "data: [DONE]\n\n"
		anCall      = `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c1","name":"shell"}}` + "\n\n"
		anHalf      = `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"a\":"}}` + "\n\n"
		anRest      = `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"1}"}}` + "\n\n"
		anToolUse   = `data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}` + "\n\n"
		anLimit     = `data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}` + "\n\n"
		anStop      = `data: {"type":"message_stop"}` + "\n\n"
	)
	cases := []struct {
		name     string
		wire     config.Wire
		body     string
		requests int32
		err      string
	}{
		{"text", config.WireOpenAI, oaText + oaDone, 1, ""},
		{"tool call", config.WireOpenAI, oaCall + oaHalf + oaRest + oaDone, 1, ""},
		{"tool call without arguments", config.WireOpenAI, oaCall + oaDone, 1, ""},
		{"half tool call", config.WireOpenAI, oaCall + oaHalf + oaDone, 1, "openai: the reply ended with half a tool call and no finish_reason"},
		{"no content", config.WireOpenAI, oaDone, 1, "openai: the reply ended with no content and no finish_reason"},
		{"only reasoning", config.WireOpenAI, oaReasoning + oaDone, 1, "openai: the reply ended with no content and no finish_reason"},
		{"half tool call, no end marker", config.WireOpenAI, oaCall + oaHalf, 4, "stream ended early"},
		{"string error", config.WireOpenAI, `data: {"error":"busy"}` + "\n\n", 1, "openai: stream error: busy"},
		{"top-level error", config.WireOpenAI, `data: {"object":"error","message":"busy","code":503}` + "\n\n" + oaDone, 1, "openai: stream error (503): busy"},
		{"anthropic tool call", config.WireAnthropic, anCall + anHalf + anRest + anToolUse + anStop, 1, ""},
		{"anthropic half tool call", config.WireAnthropic, anCall + anHalf + anToolUse + anStop, 1, "anthropic: the reply ended with half a tool call"},
		{"anthropic tool call without input", config.WireAnthropic, anCall + anToolUse + anStop, 1, "anthropic: the reply ended with half a tool call"},
		{"anthropic half tool call at the token limit", config.WireAnthropic, anCall + anHalf + anLimit + anStop, 1, ""},
		{"anthropic half tool call, no end marker", config.WireAnthropic, anCall + anHalf + anToolUse, 4, "stream ended early"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var count int32
			last := lastEvent(t, tc.wire, replyServer(t, "text/event-stream", tc.body, &count).URL)
			if n := atomic.LoadInt32(&count); n != tc.requests {
				t.Errorf("requests = %d, want %d", n, tc.requests)
			}
			if tc.err == "" {
				if last.Kind != common.EventTurnDone {
					t.Errorf("last event = %+v, want EventTurnDone", last)
				}
				return
			}
			if last.Kind != common.EventError || last.Err.Error() != tc.err {
				t.Errorf("last event = %+v, want the error %q", last, tc.err)
			}
		})
	}
}

func TestWire_StreamAfterFiller(t *testing.T) {
	pings := strings.Repeat(": ping\n", 600)
	for name, filler := range map[string]string{
		"retry then comments":    "retry: 3000\n" + pings,
		"id then comments":       "id: 1\n\n" + pings,
		"comments then retry":    pings + "retry: 3000\n\n",
		"spaces":                 strings.Repeat(" ", 4096) + "\n",
		"spaces and tabs":        strings.Repeat(" \t", 50<<10) + "\r\n",
		"many lines of spaces":   strings.Repeat("    \n", 2000),
		"spaces then comments":   strings.Repeat(" ", 4096) + "\n" + pings,
		"spaces after a comment": ": hi\n" + strings.Repeat(" ", 5000) + "\n",
	} {
		for _, w := range wires {
			t.Run(w.name+"/"+name, func(t *testing.T) {
				var count int32
				last := lastEvent(t, w.wire, replyServer(t, "text/event-stream", filler+w.okStream, &count).URL)
				if last.Kind != common.EventTurnDone {
					t.Errorf("last event = %+v, want EventTurnDone", last)
				}
				if n := atomic.LoadInt32(&count); n != 1 {
					t.Errorf("requests = %d, want 1", n)
				}
			})
		}
	}
}

func TestWire_ServerTimeoutIsNotRetried(t *testing.T) {
	const liteLLM = "litellm.Timeout: APITimeoutError - Request timed out. Error_str: Timeout on reading data from socket"
	replies := map[config.Wire]map[string]string{
		config.WireOpenAI: {
			"LiteLLM": `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"","role":"assistant"}}]}` + "\n\n" +
				`data: {"error": {"message": "` + liteLLM + `", "type": "invalid_request_error", "param": null, "code": "408"}}` + "\n\ndata: [DONE]\n\n",
			"504 as server_error": `data: {"error":{"message":"slow","type":"server_error","code":504}}` + "\n\n",
		},
		config.WireAnthropic: {
			"LiteLLM": "event: message_start\n" + `data: {"type": "message_start", "message": {"id": "m", "usage": {"input_tokens": 0}}}` + "\n\n" +
				"event: error\n" + `data: {"type": "error", "error": {"type": "api_error", "message": "` + liteLLM + `"}}` + "\n\n",
			"timeout_error": "event: error\n" + `data: {"type":"error","error":{"type":"timeout_error","message":"slow"}}` + "\n\n",
		},
	}
	for _, w := range wires {
		handlers := map[string]http.HandlerFunc{}
		for name, reply := range replies[w.wire] {
			handlers["stream/"+name] = func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "text/event-stream")
				_, _ = rw.Write([]byte(reply))
			}
		}
		for _, code := range []int{408, 504, 524} {
			handlers[fmt.Sprintf("status/%d", code)] = func(rw http.ResponseWriter, r *http.Request) {
				http.Error(rw, "slow", code)
			}
		}
		for name, handler := range handlers {
			t.Run(w.name+"/"+name, func(t *testing.T) {
				var count int32
				srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&count, 1)
					handler(rw, r)
				}))
				defer srv.Close()
				three := 3
				c, err := llm.New(config.ModelConfig{Wire: w.wire, BaseURL: srv.URL, ModelName: "m"}, "k",
					&config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &three, BaseMs: 1})
				if err != nil {
					t.Fatal(err)
				}
				ch, err := c.Stream(context.Background(), wireRequest())
				if err == nil {
					for e := range ch {
						err = e.Err
					}
				}
				if err == nil || !strings.Contains(err.Error(), "the server or a proxy timed out") {
					t.Errorf("err = %v, want it to say that the server or a proxy timed out", err)
				}
				if n := atomic.LoadInt32(&count); n != 1 {
					t.Errorf("requests = %d, want 1", n)
				}
			})
		}
	}
}
