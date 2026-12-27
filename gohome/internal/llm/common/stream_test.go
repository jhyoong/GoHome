package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamRequest_HappyPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	pump := func(io.Reader) iter.Seq[StreamEvent] {
		return slices.Values([]StreamEvent{{Kind: EventTextDelta, TextDelta: "hello"}, {Kind: EventTurnDone}})
	}

	got, _, err := streamWith(context.Background(), srv, StreamConfig{Retry: RetryPolicy{MaxRetries: 1}}, pump)
	if err != nil {
		t.Fatalf("StreamRequest error: %v", err)
	}
	if len(got) != 2 || got[0].Kind != EventTextDelta || got[0].TextDelta != "hello" || got[1].Kind != EventTurnDone {
		t.Errorf("unexpected events: %+v", got)
	}
}

func TestStreamRequest_4xxError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	pump := func(io.Reader) iter.Seq[StreamEvent] {
		t.Fatal("pump should not be called on 4xx")
		return nil
	}

	_, _, err := streamWith(context.Background(), srv, StreamConfig{Retry: RetryPolicy{MaxRetries: 1}}, pump)
	if err == nil {
		t.Fatal("expected error for 401 response")
	}
	if !strings.Contains(err.Error(), "test 401") {
		t.Errorf("error should contain prefix and status code: %v", err)
	}
}

func TestStreamRequest_ContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())

	ch, err := StreamRequest(ctx, StreamConfig{
		HTTPClient: &http.Client{},
		Retry:      RetryPolicy{MaxRetries: 1},
		Prefix:     "test",
	}, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, nil)
	}, readAllPump)
	if err != nil {
		t.Fatalf("StreamRequest error: %v", err)
	}

	cancel()

	timeout := time.After(5 * time.Second)
	for done := false; !done; {
		select {
		case e, ok := <-ch:
			if !ok {
				done = true
				break
			}
			t.Errorf("event after cancel: %+v", e)
		case <-timeout:
			t.Fatal("stream still open after cancel")
		}
	}
}

func readAllPump(body io.Reader) iter.Seq[StreamEvent] {
	return func(yield func(StreamEvent) bool) {
		b, err := io.ReadAll(body)
		if err != nil {
			yield(StreamEvent{Kind: EventError, Err: err})
			return
		}
		if yield(StreamEvent{Kind: EventTextDelta, TextDelta: string(b)}) {
			yield(StreamEvent{Kind: EventTurnDone})
		}
	}
}

func TestStreamRequest_IdleTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)

	ch, err := StreamRequest(context.Background(), StreamConfig{
		HTTPClient:  &http.Client{},
		Retry:       RetryPolicy{MaxRetries: 1},
		Prefix:      "test",
		IdleTimeout: 100 * time.Millisecond,
	}, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, srv.URL, nil)
	}, readAllPump)
	if err != nil {
		t.Fatalf("StreamRequest error: %v", err)
	}

	timeout := time.After(5 * time.Second)
	var got []StreamEvent
	for done := false; !done; {
		select {
		case e, ok := <-ch:
			if !ok {
				done = true
				break
			}
			got = append(got, e)
		case <-timeout:
			t.Fatal("stream did not end after idle timeout")
		}
	}
	if len(got) != 1 || got[0].Kind != EventError {
		t.Fatalf("events: got %+v, want one error", got)
	}
	if !errors.Is(got[0].Err, ErrStreamIdle) {
		t.Errorf("error should wrap ErrStreamIdle: %v", got[0].Err)
	}
	if !strings.Contains(got[0].Err.Error(), "idle timeout") {
		t.Errorf("error should mention idle timeout: %v", got[0].Err)
	}
}

func TestStreamRequest_IdleTimerResetByData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		for i := 0; i < 5; i++ {
			_, _ = w.Write([]byte("x"))
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer srv.Close()

	got, _, err := streamWith(context.Background(), srv, StreamConfig{
		Retry:       RetryPolicy{MaxRetries: 1},
		IdleTimeout: 150 * time.Millisecond,
	}, readAllPump)
	if err != nil {
		t.Fatalf("StreamRequest error: %v", err)
	}
	if len(got) != 2 || got[0].Kind != EventTextDelta || got[0].TextDelta != "xxxxx" || got[1].Kind != EventTurnDone {
		t.Errorf("events: got %+v, want text xxxxx and turn done", got)
	}
}

func TestStreamRequest_ErrorBodyCapped(t *testing.T) {
	big := strings.Repeat("y", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, big, http.StatusBadRequest)
	}))
	defer srv.Close()

	_, _, err := streamAll(context.Background(), srv, RetryPolicy{MaxRetries: 1}, readAllPump)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(err.Error()) > MaxErrorBody+256 {
		t.Errorf("error message length %d exceeds cap %d", len(err.Error()), MaxErrorBody)
	}
}

func TestNewHTTPClient_Timeouts(t *testing.T) {
	hc := NewHTTPClient(DefaultResponseHeaderTimeout)
	if hc.Timeout != 0 {
		t.Errorf("Client.Timeout: got %v, want 0", hc.Timeout)
	}
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport: got %T, want *http.Transport", hc.Transport)
	}
	if tr.ResponseHeaderTimeout != DefaultResponseHeaderTimeout {
		t.Errorf("ResponseHeaderTimeout: got %v, want %v", tr.ResponseHeaderTimeout, DefaultResponseHeaderTimeout)
	}
	if DefaultResponseHeaderTimeout != 5*time.Minute || DefaultIdleTimeout != 5*time.Minute {
		t.Errorf("defaults: header %v idle %v, want 5m each", DefaultResponseHeaderTimeout, DefaultIdleTimeout)
	}
}

func TestStreamRequest_NoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data"))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/hang" {
			<-r.Context().Done()
		}
	}))
	hc := NewHTTPClient(time.Second)

	run := func(ctx context.Context, path string) <-chan StreamEvent {
		ch, err := StreamRequest(ctx, StreamConfig{
			HTTPClient:  hc,
			Retry:       RetryPolicy{MaxRetries: 1},
			Prefix:      "test",
			IdleTimeout: time.Minute,
		}, func() (*http.Request, error) {
			return http.NewRequest(http.MethodPost, srv.URL+path, nil)
		}, readAllPump)
		if err != nil {
			t.Fatalf("StreamRequest error: %v", err)
		}
		return ch
	}

	for range run(context.Background(), "/") {
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := run(ctx, "/hang")
	cancel()
	for range ch {
	}

	hc.CloseIdleConnections()
	srv.Close()

	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		buf := make([]byte, 1<<16)
		t.Errorf("goroutines: before %d, after %d\n%s", before, n, buf[:runtime.Stack(buf, true)])
	}
}

func TestStreamRequest_SlowConsumerNotIdle(t *testing.T) {
	const n = 40
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", n)))
	}))
	defer srv.Close()

	bytePump := func(body io.Reader) iter.Seq[StreamEvent] {
		return func(yield func(StreamEvent) bool) {
			buf := make([]byte, 1)
			for {
				k, err := body.Read(buf)
				if k > 0 && !yield(StreamEvent{Kind: EventTextDelta, TextDelta: string(buf[:k])}) {
					return
				}
				if err != nil {
					if !errors.Is(err, io.EOF) {
						yield(StreamEvent{Kind: EventError, Err: err})
						return
					}
					yield(StreamEvent{Kind: EventTurnDone})
					return
				}
			}
		}
	}

	ch, err := StreamRequest(context.Background(), StreamConfig{
		HTTPClient:  &http.Client{},
		Retry:       RetryPolicy{MaxRetries: 1},
		Prefix:      "test",
		IdleTimeout: 100 * time.Millisecond,
	}, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, srv.URL, nil)
	}, bytePump)
	if err != nil {
		t.Fatalf("StreamRequest error: %v", err)
	}

	time.Sleep(400 * time.Millisecond)
	var got []StreamEvent
	for e := range ch {
		got = append(got, e)
	}
	if len(got) != n+1 || got[n].Kind != EventTurnDone {
		t.Fatalf("got %d events, want %d text events and turn done; last: %+v", len(got), n, got[len(got)-1])
	}
	for _, e := range got[:n] {
		if e.Kind != EventTextDelta {
			t.Fatalf("unexpected event: %+v", e)
		}
	}
}

func TestStreamRequest_RejectedStatus(t *testing.T) {
	cases := []struct {
		code int
		want bool
	}{
		{http.StatusBadRequest, true},
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusNotFound, false},
		{http.StatusRequestTimeout, false},
		{http.StatusRequestEntityTooLarge, true},
		{http.StatusUnprocessableEntity, true},
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
		{http.StatusServiceUnavailable, false},
		{http.StatusGatewayTimeout, false},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "no", tc.code)
			}))
			defer srv.Close()
			_, _, err := streamAll(context.Background(), srv, RetryPolicy{}, func(io.Reader) iter.Seq[StreamEvent] { return nil })
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := MayRejectImages(err); got != tc.want {
				t.Errorf("MayRejectImages(%v) = %v, want %v", err, got, tc.want)
			}
		})
	}
}

func TestMayRejectImages_OtherErrors(t *testing.T) {
	for _, err := range []error{
		nil,
		errors.New("connection refused"),
		ErrHeaderTimeout,
		ErrStreamIdle,
		context.DeadlineExceeded,
	} {
		if MayRejectImages(err) {
			t.Errorf("MayRejectImages(%v) = true, want false", err)
		}
	}
}

func scriptedPump(turns [][]StreamEvent, calls *int32) func(io.Reader) iter.Seq[StreamEvent] {
	return func(io.Reader) iter.Seq[StreamEvent] {
		n := atomic.AddInt32(calls, 1)
		var events []StreamEvent
		if int(n) <= len(turns) {
			events = turns[n-1]
		}
		return slices.Values(events)
	}
}

var okTurn = []StreamEvent{{Kind: EventTextDelta, TextDelta: "ok"}, {Kind: EventTurnDone, StopReason: "end_turn"}}

func statusServer(t *testing.T, statuses []int, count *int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(count, 1)
		if int(n) <= len(statuses) {
			http.Error(w, "fail", statuses[n-1])
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func streamWith(ctx context.Context, srv *httptest.Server, cfg StreamConfig, pump func(io.Reader) iter.Seq[StreamEvent]) ([]StreamEvent, []RetryInfo, error) {
	var retries []RetryInfo
	cfg.HTTPClient = &http.Client{}
	cfg.Prefix = "test"
	onRetry := cfg.OnRetry
	cfg.OnRetry = func(i RetryInfo) {
		retries = append(retries, i)
		if onRetry != nil {
			onRetry(i)
		}
	}
	ch, err := StreamRequest(ctx, cfg, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, srv.URL, nil)
	}, pump)
	if err != nil {
		return nil, retries, err
	}
	var got []StreamEvent
	for e := range ch {
		got = append(got, e)
	}
	return got, retries, nil
}

func streamAll(ctx context.Context, srv *httptest.Server, policy RetryPolicy, pump func(io.Reader) iter.Seq[StreamEvent]) ([]StreamEvent, []RetryInfo, error) {
	return streamWith(ctx, srv, StreamConfig{Retry: policy}, pump)
}

var errBusy = fmt.Errorf("%w: busy", ErrOverloaded)

func TestStreamRequest_ClosedWithoutTurnDone(t *testing.T) {
	var count, calls int32
	srv := statusServer(t, nil, &count)
	got, _, err := streamAll(context.Background(), srv, fixed(3, 0),
		scriptedPump([][]StreamEvent{{{Kind: EventTextDelta, TextDelta: "partial"}}}, &calls))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Kind != EventTextDelta || got[1].Kind != EventError || !errors.Is(got[1].Err, ErrStreamEndedEarly) {
		t.Fatalf("events = %+v, want the text and an ErrStreamEndedEarly error", got)
	}
	if n := atomic.LoadInt32(&count); n != 1 {
		t.Errorf("requests = %d, want 1 (content was sent, so no retry)", n)
	}
}

func TestStreamRequest_EarlyFailureRetried(t *testing.T) {
	cases := []struct {
		name  string
		first []StreamEvent
		want  error
	}{
		{"closed with no events", []StreamEvent{}, ErrStreamEndedEarly},
		{"ended early event", []StreamEvent{{Kind: EventError, Err: ErrStreamEndedEarly}}, ErrStreamEndedEarly},
		{"transient error", []StreamEvent{{Kind: EventError, Err: Transient(errors.New("api_error"))}}, ErrTransient},
		{"overloaded", []StreamEvent{{Kind: EventError, Err: errBusy}}, ErrOverloaded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var count, calls int32
			srv := statusServer(t, nil, &count)
			got, retries, err := streamAll(context.Background(), srv, fixed(1, 0), scriptedPump([][]StreamEvent{tc.first, okTurn}, &calls))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[0].TextDelta != "ok" || got[1].Kind != EventTurnDone {
				t.Fatalf("events = %+v, want only the second stream", got)
			}
			if n := atomic.LoadInt32(&count); n != 2 {
				t.Errorf("requests = %d, want 2", n)
			}
			if len(retries) != 1 || retries[0].Retry != 1 || retries[0].MaxRetries != 1 || !errors.Is(retries[0].Err, tc.want) {
				t.Errorf("retries = %+v, want one retry 1/1 for %v", retries, tc.want)
			}
		})
	}
}

func TestStreamRequest_StreamFailureNotRetried(t *testing.T) {
	idle := fmt.Errorf("test: %w: no data received for 5m0s", ErrStreamIdle)
	partial := StreamEvent{Kind: EventTextDelta, TextDelta: "partial"}
	cases := []struct {
		name  string
		first []StreamEvent
		want  error
	}{
		{"transient error after content", []StreamEvent{partial, {Kind: EventError, Err: Transient(errors.New("api_error"))}}, ErrTransient},
		{"overloaded after content", []StreamEvent{partial, {Kind: EventError, Err: errBusy}}, ErrOverloaded},
		{"closed after content", []StreamEvent{partial}, ErrStreamEndedEarly},
		{"idle timeout", []StreamEvent{{Kind: EventError, Err: idle}}, ErrStreamIdle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var count, calls int32
			srv := statusServer(t, nil, &count)
			got, retries, err := streamAll(context.Background(), srv, fixed(3, 0), scriptedPump([][]StreamEvent{tc.first, okTurn}, &calls))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 || got[len(got)-1].Kind != EventError || !errors.Is(got[len(got)-1].Err, tc.want) {
				t.Fatalf("events = %+v, want the last to be a %v error", got, tc.want)
			}
			if n := atomic.LoadInt32(&count); n != 1 || len(retries) != 0 {
				t.Errorf("requests = %d, retries = %d, want 1 and 0", n, len(retries))
			}
		})
	}
}

func TestStreamRequest_StreamRetriesExhausted(t *testing.T) {
	cutOff := fmt.Errorf("sse: %w: %w", ErrStreamEndedEarly, io.ErrUnexpectedEOF)
	cases := []struct {
		name  string
		first []StreamEvent
		want  error
	}{
		{"closed with no events", []StreamEvent{}, ErrStreamEndedEarly},
		{"ended early event", []StreamEvent{{Kind: EventError, Err: ErrStreamEndedEarly}}, ErrStreamEndedEarly},
		{"transient error", []StreamEvent{{Kind: EventError, Err: Transient(errors.New("api_error"))}}, ErrTransient},
		{"overloaded", []StreamEvent{{Kind: EventError, Err: errBusy}}, ErrOverloaded},
		{"body cut off", []StreamEvent{{Kind: EventError, Err: cutOff}}, io.ErrUnexpectedEOF},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var count, calls int32
			srv := statusServer(t, nil, &count)
			got, retries, err := streamAll(context.Background(), srv, fixed(1, 0), scriptedPump([][]StreamEvent{tc.first, tc.first, okTurn}, &calls))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Kind != EventError || !errors.Is(got[0].Err, tc.want) {
				t.Fatalf("events = %+v, want one %v error", got, tc.want)
			}
			if n := atomic.LoadInt32(&count); n != 2 || len(retries) != 1 {
				t.Errorf("requests = %d, retries = %d, want 2 and 1", n, len(retries))
			}
		})
	}
}

func TestStreamRequest_StreamRetriesNoLimit(t *testing.T) {
	turns := make([][]StreamEvent, 10)
	for i := range turns {
		turns[i] = []StreamEvent{{Kind: EventError, Err: errBusy}}
	}
	var count, calls int32
	srv := statusServer(t, nil, &count)
	got, _, err := streamAll(context.Background(), srv, fixed(-1, 0), scriptedPump(append(turns, okTurn), &calls))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Kind != EventTurnDone {
		t.Fatalf("events = %+v, want the ok stream", got)
	}
	if n := atomic.LoadInt32(&count); n != 11 {
		t.Errorf("requests = %d, want 11", n)
	}
}

func TestStreamRequest_HTTPAndStreamRetriesShareCount(t *testing.T) {
	t.Run("limit reached", func(t *testing.T) {
		var count, calls int32
		srv := statusServer(t, []int{http.StatusServiceUnavailable}, &count)
		got, retries, err := streamAll(context.Background(), srv, fixed(1, 0), scriptedPump([][]StreamEvent{{}, okTurn}, &calls))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !errors.Is(got[0].Err, ErrStreamEndedEarly) {
			t.Fatalf("events = %+v, want one ErrStreamEndedEarly error", got)
		}
		if n := atomic.LoadInt32(&count); n != 2 || len(retries) != 1 {
			t.Errorf("requests = %d, retries = %d, want 2 and 1", n, len(retries))
		}
	})
	t.Run("within limit", func(t *testing.T) {
		var count, calls int32
		srv := statusServer(t, []int{http.StatusServiceUnavailable}, &count)
		got, retries, err := streamAll(context.Background(), srv, fixed(2, 0), scriptedPump([][]StreamEvent{{}, okTurn}, &calls))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[1].Kind != EventTurnDone {
			t.Fatalf("events = %+v, want the ok stream", got)
		}
		if n := atomic.LoadInt32(&count); n != 3 {
			t.Errorf("requests = %d, want 3", n)
		}
		if len(retries) != 2 || retries[0].Retry != 1 || retries[1].Retry != 2 ||
			!strings.Contains(retries[0].Err.Error(), "503") || !errors.Is(retries[1].Err, ErrStreamEndedEarly) {
			t.Errorf("retries = %+v, want 1 (http 503) then 2 (stream ended early)", retries)
		}
	})
}

func TestStreamRequest_StreamRetryGetsRejected(t *testing.T) {
	var count, calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&count, 1) == 2 {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	got, _, err := streamAll(context.Background(), srv, fixed(3, 0), scriptedPump([][]StreamEvent{{}, okTurn}, &calls))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != EventError || !MayRejectImages(got[0].Err) {
		t.Fatalf("events = %+v, want one rejected-status error", got)
	}
}

func TestStreamRequest_StreamRetryWaitStopsOnCancel(t *testing.T) {
	var count, calls int32
	srv := statusServer(t, nil, &count)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := StreamConfig{Retry: fixed(1, time.Hour), OnRetry: func(RetryInfo) { cancel() }}
	done := make(chan []StreamEvent)
	go func() {
		got, _, _ := streamWith(ctx, srv, cfg, scriptedPump([][]StreamEvent{{}, okTurn}, &calls))
		done <- got
	}()
	select {
	case got := <-done:
		if len(got) != 0 {
			t.Errorf("events = %+v, want none after a cancel", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not end after a cancel during the retry wait")
	}
	if n := atomic.LoadInt32(&count); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestStreamRequest_NotFoundNamesURL(t *testing.T) {
	for status, named := range map[int]bool{http.StatusNotFound: true, http.StatusBadRequest: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "no", status)
		}))
		host := strings.TrimPrefix(srv.URL, "http://")
		_, err := streamFrom(context.Background(), "http://user:secret@"+host+"/v2/messages")
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "/v2/messages") != named || strings.Contains(err.Error(), "secret") {
			t.Errorf("status %d: err = %v, want the URL named: %v, and never the password", status, err, named)
		}
	}
}

func TestCollectText(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name       string
		events     []StreamEvent
		text, stop string
		err        error
	}{
		{"whole reply", []StreamEvent{{Kind: EventThinkingDelta, ThinkingDelta: "hm"}, {Kind: EventTextDelta, TextDelta: "a"},
			{Kind: EventTextDelta, TextDelta: "b"}, {Kind: EventTurnDone, StopReason: "end_turn"}}, "ab", "end_turn", nil},
		{"cut off", []StreamEvent{{Kind: EventTextDelta, TextDelta: "a"}}, "", "", ErrStreamEndedEarly},
		{"error", []StreamEvent{{Kind: EventTextDelta, TextDelta: "a"}, {Kind: EventError, Err: boom}}, "", "", boom},
	} {
		t.Run(c.name, func(t *testing.T) {
			events := make(chan StreamEvent, len(c.events))
			for _, ev := range c.events {
				events <- ev
			}
			close(events)
			text, stop, err := CollectText(context.Background(), events)
			if text != c.text || stop != c.stop || !errors.Is(err, c.err) {
				t.Errorf("CollectText = %q, %q, %v; want %q, %q, %v", text, stop, err, c.text, c.stop, c.err)
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	events := make(chan StreamEvent)
	close(events)
	if _, _, err := CollectText(ctx, events); !errors.Is(err, context.Canceled) {
		t.Errorf("after a cancel: %v, want Canceled", err)
	}
}
