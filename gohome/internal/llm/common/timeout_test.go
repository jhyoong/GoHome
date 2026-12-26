package common

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func slowHeaderServer(t *testing.T, count *int32) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(count, 1)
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

func TestDoWithRetry_HeaderTimeoutNotRetried(t *testing.T) {
	var count int32
	srv := slowHeaderServer(t, &count)

	var retries int
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := doRetry(ctx, NewHTTPClient(50*time.Millisecond), fixed(3, 0), func(RetryInfo) { retries++ }, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, nil)
	})
	if !errors.Is(err, ErrHeaderTimeout) {
		t.Fatalf("err = %v, want ErrHeaderTimeout", err)
	}
	if n := atomic.LoadInt32(&count); n != 1 || retries != 0 {
		t.Errorf("requests = %d, retries = %d, want 1 and 0", n, retries)
	}
	for _, want := range []string{"50ms", "headerTimeoutMs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestDoWithRetry_ConnectionErrorStillRetried(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	var retries int
	_, err := doRetry(context.Background(), NewHTTPClient(time.Second), fixed(2, 0), func(RetryInfo) { retries++ }, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, url, nil)
	})
	if err == nil || errors.Is(err, ErrHeaderTimeout) {
		t.Fatalf("err = %v, want a connection error", err)
	}
	if retries != 2 {
		t.Errorf("retries = %d, want 2", retries)
	}
}

func TestStreamRequest_HeaderTimeoutError(t *testing.T) {
	var count int32
	srv := slowHeaderServer(t, &count)

	_, err := StreamRequest(context.Background(), StreamConfig{
		HTTPClient: NewHTTPClient(50 * time.Millisecond),
		Retry:      fixed(3, 0),
		Prefix:     "test",
	}, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, srv.URL, nil)
	}, readAllPump)
	if !errors.Is(err, ErrHeaderTimeout) {
		t.Fatalf("err = %v, want ErrHeaderTimeout", err)
	}
	if n := atomic.LoadInt32(&count); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestNewHTTPClient_ZeroUsesDefault(t *testing.T) {
	tr := NewHTTPClient(0).Transport.(*http.Transport)
	if tr.ResponseHeaderTimeout != DefaultResponseHeaderTimeout {
		t.Errorf("ResponseHeaderTimeout = %v, want %v", tr.ResponseHeaderTimeout, DefaultResponseHeaderTimeout)
	}
}

func TestStreamRequest_IdleTimeoutNamesSetting(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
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
		Prefix:      "test",
		IdleTimeout: 50 * time.Millisecond,
	}, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, srv.URL, nil)
	}, readAllPump)
	if err != nil {
		t.Fatalf("StreamRequest: %v", err)
	}
	var got []StreamEvent
	for e := range ch {
		got = append(got, e)
	}
	if len(got) != 1 || !errors.Is(got[0].Err, ErrStreamIdle) || !strings.Contains(got[0].Err.Error(), "idleTimeoutMs") {
		t.Fatalf("events = %+v, want one idle error that names idleTimeoutMs", got)
	}
}

func TestRetryableStreamError(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{ErrOverloaded, true},
		{Transient(errors.New("api_error")), true},
		{ErrStreamEndedEarly, true},
		{errors.New("invalid_request_error"), false},
		{ErrStreamIdle, false},
		{ErrHeaderTimeout, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := RetryableStreamError(c.err); got != c.want {
			t.Errorf("RetryableStreamError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
	if got := Transient(errors.New("boom")).Error(); got != "boom" {
		t.Errorf("Transient keeps the message: got %q", got)
	}
}

func TestRetryableStatus(t *testing.T) {
	for code, want := range map[int]bool{429: true, 500: true, 529: true, 409: true, 408: false, 504: false, 524: false, 400: false, 401: false, 200: false} {
		if got := RetryableStatus(code); got != want {
			t.Errorf("RetryableStatus(%d) = %v, want %v", code, got, want)
		}
	}
}

func stalledErrorServer(t *testing.T, status int, gzipped bool, count *int32) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(count, 1) > 1 {
			_, _ = w.Write([]byte("ok"))
			return
		}
		if gzipped {
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(status)
			zw := gzip.NewWriter(w)
			_, _ = zw.Write([]byte("partial detail"))
			_ = zw.Flush()
		} else {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("partial detail"))
		}
		w.(http.Flusher).Flush()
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

func shortErrorBodyWait(t *testing.T) {
	t.Helper()
	orig := errorBodyWait
	errorBodyWait = 50 * time.Millisecond
	t.Cleanup(func() { errorBodyWait = orig })
}

func streamFrom(ctx context.Context, url string) (<-chan StreamEvent, error) {
	return StreamRequest(ctx, StreamConfig{
		HTTPClient: NewHTTPClient(time.Minute),
		Retry:      fixed(3, 0),
		Prefix:     "test",
	}, func() (*http.Request, error) {
		return http.NewRequest(http.MethodPost, url, nil)
	}, readAllPump)
}

func TestStreamRequest_StalledErrorBodyKeepsStatus(t *testing.T) {
	shortErrorBodyWait(t)
	var count int32
	srv := stalledErrorServer(t, http.StatusBadRequest, false, &count)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	_, err := streamFrom(ctx, srv.URL)

	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusBadRequest || se.Body != "partial detail" {
		t.Fatalf("err = %v, want status 400 with the part of the body that came", err)
	}
	if ctx.Err() != nil {
		t.Error("the request waited for the caller's deadline")
	}
	if n := atomic.LoadInt32(&count); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestStreamRequest_StalledRetryableErrorIsRetried(t *testing.T) {
	for name, gzipped := range map[string]bool{
		"plain": false,
		"gzip":  true,
	} {
		t.Run(name, func(t *testing.T) {
			shortErrorBodyWait(t)
			var count int32
			srv := stalledErrorServer(t, http.StatusInternalServerError, gzipped, &count)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			ch, err := streamFrom(ctx, srv.URL)
			if err != nil {
				t.Fatalf("StreamRequest: %v", err)
			}
			for range ch {
			}
			if n := atomic.LoadInt32(&count); n < 2 || ctx.Err() != nil {
				t.Errorf("requests = %d, ctx = %v, want a retry before the deadline", n, ctx.Err())
			}
		})
	}
}
