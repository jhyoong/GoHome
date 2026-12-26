package common

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixed(n int, d time.Duration) RetryPolicy {
	return RetryPolicy{Mode: RetryModeFixed, MaxRetries: n, Base: d}
}

func doRetry(ctx context.Context, hc *http.Client, policy RetryPolicy, onRetry func(RetryInfo), buildReq func() (*http.Request, error)) (*http.Response, error) {
	resp, _, err := doWithRetry(ctx, hc, policy, onRetry, 0, buildReq)
	return resp, err
}

func TestDoWithRetry_503TwiceThen200(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n < 3 {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	resp, err := doRetry(context.Background(), &http.Client{}, fixed(3, 0), nil, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err != nil {
		t.Fatalf("doRetry error: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status: got %d, want 200", resp.StatusCode)
	}
	if atomic.LoadInt32(&attempts) != 3 {
		t.Errorf("expected 3 attempts, got %d", atomic.LoadInt32(&attempts))
	}
}

func TestDoWithRetry_ContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := doRetry(ctx, &http.Client{}, fixed(3, 0), nil, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	})
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

type cancelThen503 struct{ cancel context.CancelFunc }

func (c cancelThen503) RoundTrip(*http.Request) (*http.Response, error) {
	c.cancel()
	return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody, Header: http.Header{}}, nil
}

func TestDoWithRetry_NoRetryNoticeAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var notices int
	_, err := doRetry(ctx, &http.Client{Transport: cancelThen503{cancel}}, fixed(3, 0), func(RetryInfo) { notices++ },
		func() (*http.Request, error) {
			return http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
		})
	if err == nil {
		t.Fatal("expected an error after the cancel")
	}
	if notices != 0 {
		t.Errorf("retry notices = %d, want 0 after a cancel", notices)
	}
}

func recordSleeps(t *testing.T) *[]time.Duration {
	t.Helper()
	var got []time.Duration
	orig := sleepFn
	sleepFn = func(ctx context.Context, d time.Duration) error {
		got = append(got, d)
		return ctx.Err()
	}
	t.Cleanup(func() { sleepFn = orig })
	return &got
}

func noJitter(t *testing.T) {
	t.Helper()
	orig := jitterFn
	jitterFn = func(d time.Duration) time.Duration { return d }
	t.Cleanup(func() { jitterFn = orig })
}

func failThenOK(status int, failures int32, header http.Header, attempts *int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(attempts, 1)
		if n <= failures {
			for k, v := range header {
				w.Header()[k] = v
			}
			http.Error(w, "fail", status)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func TestDoWithRetry_RetryableStatuses(t *testing.T) {
	recordSleeps(t)
	for _, status := range []int{409, 429, 500, 502, 503, 529} {
		var attempts int32
		srv := httptest.NewServer(failThenOK(status, 1, nil, &attempts))
		resp, err := doRetry(context.Background(), &http.Client{}, fixed(1, 0), nil, func() (*http.Request, error) {
			return http.NewRequest(http.MethodGet, srv.URL, nil)
		})
		if err != nil {
			t.Fatalf("status %d: doRetry error: %v", status, err)
		}
		_ = resp.Body.Close()
		srv.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status %d: final status %d, want 200", status, resp.StatusCode)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Errorf("status %d: attempts %d, want 2", status, got)
		}
	}
}

func TestDoWithRetry_StatusesNotRetried(t *testing.T) {
	recordSleeps(t)
	for _, status := range []int{400, 401, 403, 404, 408, 413, 422, 504, 524} {
		var attempts int32
		srv := httptest.NewServer(failThenOK(status, 1, nil, &attempts))
		resp, err := doRetry(context.Background(), &http.Client{}, fixed(2, 0), nil, func() (*http.Request, error) {
			return http.NewRequest(http.MethodGet, srv.URL, nil)
		})
		if err != nil {
			t.Fatalf("status %d: doRetry error: %v", status, err)
		}
		_ = resp.Body.Close()
		srv.Close()
		if resp.StatusCode != status {
			t.Errorf("status %d: got %d", status, resp.StatusCode)
		}
		if got := atomic.LoadInt32(&attempts); got != 1 {
			t.Errorf("status %d: attempts %d, want 1", status, got)
		}
	}
}

func TestDoWithRetry_RetryAfter(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		header   string
		base     time.Duration
		min, max time.Duration
	}{
		{"seconds", 429, "7", 250 * time.Millisecond, 7 * time.Second, 7 * time.Second},
		{"http date", 503, time.Now().Add(20 * time.Second).UTC().Format(http.TimeFormat), 250 * time.Millisecond, 17 * time.Second, 20 * time.Second},
		{"capped", 429, "3600", 0, MaxRetryAfter, MaxRetryAfter},
		{"zero", 429, "0", 250 * time.Millisecond, 250 * time.Millisecond, 250 * time.Millisecond},
		{"date in the past", 503, time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat), 250 * time.Millisecond, 250 * time.Millisecond, 250 * time.Millisecond},
		{"shorter than the policy delay", 429, "1", 3 * time.Second, 3 * time.Second, 3 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sleeps := recordSleeps(t)
			noJitter(t)
			var attempts int32
			srv := httptest.NewServer(failThenOK(tt.status, 1, http.Header{"Retry-After": {tt.header}}, &attempts))
			defer srv.Close()

			resp, err := doRetry(context.Background(), &http.Client{}, fixed(1, tt.base), nil, func() (*http.Request, error) {
				return http.NewRequest(http.MethodGet, srv.URL, nil)
			})
			if err != nil {
				t.Fatalf("doRetry error: %v", err)
			}
			_ = resp.Body.Close()
			if len(*sleeps) != 1 || (*sleeps)[0] < tt.min || (*sleeps)[0] > tt.max {
				t.Errorf("sleeps: got %v, want one sleep in [%v, %v]", *sleeps, tt.min, tt.max)
			}
		})
	}
}

func TestDoWithRetry_JitterAppliedToBackoff(t *testing.T) {
	sleeps := recordSleeps(t)
	orig := jitterFn
	jitterFn = func(d time.Duration) time.Duration { return d + time.Millisecond }
	t.Cleanup(func() { jitterFn = orig })

	var attempts int32
	srv := httptest.NewServer(failThenOK(503, 2, nil, &attempts))
	defer srv.Close()

	resp, err := doRetry(context.Background(), &http.Client{}, RetryPolicy{Mode: RetryModeExponential, MaxRetries: 2, Base: 100 * time.Millisecond, MaxDelay: time.Second}, nil, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err != nil {
		t.Fatalf("doRetry error: %v", err)
	}
	_ = resp.Body.Close()
	want := []time.Duration{101 * time.Millisecond, 201 * time.Millisecond}
	if len(*sleeps) != 2 || (*sleeps)[0] != want[0] || (*sleeps)[1] != want[1] {
		t.Errorf("sleeps: got %v, want %v", *sleeps, want)
	}
}

func TestDefaultJitter_Bounded(t *testing.T) {
	d := time.Second
	for i := 0; i < 1000; i++ {
		got := defaultJitter(d)
		if got < d || got >= d+d/2 {
			t.Fatalf("defaultJitter(%v) = %v, want in [%v, %v)", d, got, d, d+d/2)
		}
	}
	if got := defaultJitter(0); got != 0 {
		t.Errorf("defaultJitter(0) = %v, want 0", got)
	}
}

func TestDoWithRetry_ContextCancelDuringSleep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()
	_, err := doRetry(ctx, &http.Client{}, fixed(1, time.Hour), nil, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	})
	if err == nil {
		t.Fatal("expected error after cancel")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("doRetry did not stop sleeping on cancel")
	}
}

func TestDoWithRetry_ErrorBodyCapped(t *testing.T) {
	recordSleeps(t)
	big := strings.Repeat("x", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, big, http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	_, err := doRetry(context.Background(), &http.Client{}, fixed(1, 0), nil, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(err.Error()) > MaxErrorBody+256 {
		t.Errorf("error message length %d exceeds cap %d", len(err.Error()), MaxErrorBody)
	}
}

func TestRetryPolicy_Delay(t *testing.T) {
	noJitter(t)
	exp := RetryPolicy{Mode: RetryModeExponential, MaxRetries: -1, Base: 250 * time.Millisecond, MaxDelay: 3 * time.Second}
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second}
	for n, w := range want {
		if got := exp.Delay(n); got != w {
			t.Errorf("exponential Delay(%d) = %v, want %v", n, got, w)
		}
	}
	if got := exp.Delay(1000); got != 3*time.Second {
		t.Errorf("exponential Delay(1000) = %v, want 3s", got)
	}
	fx := fixed(5, 2*time.Second)
	for n := range 4 {
		if got := fx.Delay(n); got != 2*time.Second {
			t.Errorf("fixed Delay(%d) = %v, want 2s", n, got)
		}
	}
}

func TestRetryPolicy_DelayJitterCapped(t *testing.T) {
	orig := jitterFn
	jitterFn = func(d time.Duration) time.Duration { return d + d/2 }
	t.Cleanup(func() { jitterFn = orig })
	p := RetryPolicy{Mode: RetryModeExponential, Base: time.Second, MaxDelay: 4 * time.Second}
	if got := p.Delay(5); got != 4*time.Second {
		t.Errorf("Delay(5) = %v, want the 4s cap", got)
	}
}

func TestRetryPolicy_Allows(t *testing.T) {
	if fixed(0, 0).Allows(0) {
		t.Error("maxRetries 0 allowed a retry")
	}
	if p := fixed(2, 0); !p.Allows(1) || p.Allows(2) {
		t.Error("maxRetries 2: want retries 0 and 1 only")
	}
	if !fixed(-1, 0).Allows(1_000_000) {
		t.Error("maxRetries -1 stopped retrying")
	}
}

func TestDoWithRetry_NoLimit(t *testing.T) {
	recordSleeps(t)
	var attempts int32
	srv := httptest.NewServer(failThenOK(503, 20, nil, &attempts))
	defer srv.Close()

	resp, err := doRetry(context.Background(), &http.Client{}, fixed(-1, 0), nil, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err != nil {
		t.Fatalf("doRetry error: %v", err)
	}
	_ = resp.Body.Close()
	if got := atomic.LoadInt32(&attempts); got != 21 {
		t.Errorf("attempts %d, want 21", got)
	}
}

func TestDoWithRetry_NoRetries(t *testing.T) {
	sleeps := recordSleeps(t)
	var attempts int32
	srv := httptest.NewServer(failThenOK(503, 1, nil, &attempts))
	defer srv.Close()

	_, err := doRetry(context.Background(), &http.Client{}, fixed(0, 0), nil, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err == nil {
		t.Fatal("expected error with maxRetries 0")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 || len(*sleeps) != 0 {
		t.Errorf("attempts %d, sleeps %v; want 1 attempt and no sleep", got, *sleeps)
	}
}

func TestDoWithRetry_OnRetry(t *testing.T) {
	recordSleeps(t)
	noJitter(t)
	var attempts int32
	srv := httptest.NewServer(failThenOK(503, 2, nil, &attempts))
	defer srv.Close()

	var got []RetryInfo
	policy := RetryPolicy{Mode: RetryModeExponential, MaxRetries: 5, Base: time.Second, MaxDelay: 10 * time.Second}
	resp, err := doRetry(context.Background(), &http.Client{}, policy, func(i RetryInfo) { got = append(got, i) }, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, srv.URL, nil)
	})
	if err != nil {
		t.Fatalf("doRetry error: %v", err)
	}
	_ = resp.Body.Close()
	if len(got) != 2 {
		t.Fatalf("OnRetry calls = %d, want 2", len(got))
	}
	for i, info := range got {
		if info.Retry != i+1 || info.MaxRetries != 5 || info.Err == nil || !strings.Contains(info.Err.Error(), "503") {
			t.Errorf("call %d: got %+v", i, info)
		}
	}
	if got[0].Delay != time.Second || got[1].Delay != 2*time.Second {
		t.Errorf("delays %v, %v; want 1s, 2s", got[0].Delay, got[1].Delay)
	}
}

func TestStreamRequest_ErrorAfterRetriesStaysRetryable(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	var count int32
	for name, tc := range map[string]struct {
		srv  *httptest.Server
		want bool
	}{
		"503":           {statusServer(t, []int{503, 503}, &count), true},
		"no connection": {closed, true},
		"400":           {statusServer(t, []int{400, 400}, new(int32)), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := streamAll(context.Background(), tc.srv, fixed(0, 0), readAllPump)
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := RetryableStreamError(err); got != tc.want {
				t.Errorf("RetryableStreamError(%v) = %v, want %v", err, got, tc.want)
			}
		})
	}
}
