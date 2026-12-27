package common

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const MaxRetryAfter = 60 * time.Second

const MaxErrorBody = 64 << 10

var errorBodyWait = 10 * time.Second

func readErrorBody(body io.ReadCloser) []byte {
	timer := time.AfterFunc(errorBodyWait, func() { _ = body.Close() })
	defer timer.Stop()
	b, _ := io.ReadAll(io.LimitReader(body, MaxErrorBody))
	_ = body.Close()
	return b
}

var (
	jitterFn = defaultJitter
	sleepFn  = sleepCtx
)

func defaultJitter(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	return d + rand.N(d/2+1)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const statusCloudflareTimeout = 524

func TimeoutStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout, statusCloudflareTimeout:
		return true
	}
	return false
}

func RetryableStatus(code int) bool {
	switch code {
	case http.StatusConflict, http.StatusTooManyRequests:
		return true
	}
	return code >= 500 && !TimeoutStatus(code)
}

func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return 0
		}
		if secs > int64(MaxRetryAfter/time.Second) {
			return MaxRetryAfter
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	} else {
		return 0
	}
	return min(max(d, 0), MaxRetryAfter)
}

const (
	RetryModeFixed       = "fixed"
	RetryModeExponential = "exponential"
)

type RetryPolicy struct {
	Mode       string
	MaxRetries int
	Base       time.Duration
	MaxDelay   time.Duration
}

func (p RetryPolicy) Allows(n int) bool {
	return p.MaxRetries < 0 || n < p.MaxRetries
}

func (p RetryPolicy) Delay(n int) time.Duration {
	if p.Mode != RetryModeExponential {
		return jitterFn(p.Base)
	}
	d := p.Base
	for i := 0; i < n && d < p.MaxDelay; i++ {
		d *= 2
	}
	if p.MaxDelay > 0 {
		d = min(d, p.MaxDelay)
		return min(jitterFn(d), p.MaxDelay)
	}
	return jitterFn(d)
}

type RetryInfo struct {
	Retry      int
	MaxRetries int
	Delay      time.Duration
	Err        error
}

func (s *streamer) doWithRetry(reqCtx context.Context) (*http.Response, error) {
	for {
		if s.ctx.Err() != nil {
			return nil, s.ctx.Err()
		}

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.URL, bytes.NewReader(s.body))
		if err != nil {
			return nil, err
		}
		req.Header = s.Header.Clone()

		resp, err := s.HTTPClient.Do(req)
		var retryAfter time.Duration
		switch {
		case err != nil:
			if s.ctx.Err() != nil {
				return nil, s.ctx.Err()
			}
			if hte := headerTimeoutError(s.HTTPClient, err); hte != nil {
				return nil, hte
			}
			err = Transient(fmt.Errorf("attempt %d: %w", s.retries+1, err))
		case RetryableStatus(resp.StatusCode):
			err = Transient(fmt.Errorf("http %d: %s", resp.StatusCode, readErrorBody(resp.Body)))
			retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		default:
			return resp, nil
		}

		if !s.Retry.Allows(s.retries) {
			return nil, err
		}
		if err := s.waitToRetry(max(retryAfter, s.Retry.Delay(s.retries)), err); err != nil {
			return nil, err
		}
	}
}

func (s *streamer) waitToRetry(delay time.Duration, why error) error {
	s.retries++
	if s.onRetry != nil && s.ctx.Err() == nil {
		s.onRetry(RetryInfo{Retry: s.retries, MaxRetries: s.Retry.MaxRetries, Delay: delay, Err: why})
	}
	return sleepFn(s.ctx, delay)
}
