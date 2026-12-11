package common

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MaxRetryAfter caps the delay taken from a Retry-After header.
const MaxRetryAfter = 60 * time.Second

// MaxErrorBody caps how many bytes of an error response body are read.
const MaxErrorBody = 64 << 10

// jitterFn and sleepFn are variables so tests can make retries deterministic
// and instant.
var (
	jitterFn = defaultJitter
	sleepFn  = sleepCtx
)

// defaultJitter returns a random delay in [d, 1.5d).
func defaultJitter(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	return d + rand.N(d/2+1)
}

// sleepCtx waits for d or until ctx is done, whichever comes first.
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

// RetryableStatus reports whether a response status is worth retrying:
// 408, 409, 429 and every 5xx (including 529 overloaded).
func RetryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return true
	}
	return code >= 500
}

// parseRetryAfter reads a Retry-After value given as integer seconds or an
// HTTP date. It returns false when the header is absent or invalid. The
// result is capped at MaxRetryAfter and never negative.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	var d time.Duration
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return 0, false
		}
		if secs > int64(MaxRetryAfter/time.Second) {
			return MaxRetryAfter, true
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	} else {
		return 0, false
	}
	return min(max(d, 0), MaxRetryAfter), true
}

// Retry modes.
const (
	RetryModeFixed       = "fixed"
	RetryModeExponential = "exponential"
)

// RetryPolicy says how often and how long to wait before retrying a failed
// request.
type RetryPolicy struct {
	// Mode is RetryModeFixed or RetryModeExponential.
	Mode string
	// MaxRetries is the number of retries after the first attempt. A
	// negative value means no limit.
	MaxRetries int
	// Base is the wait before the first retry, and before every retry in
	// fixed mode.
	Base time.Duration
	// MaxDelay caps the wait in exponential mode.
	MaxDelay time.Duration
}

// Allows reports whether retry number n (from 0) is within the limit.
func (p RetryPolicy) Allows(n int) bool {
	return p.MaxRetries < 0 || n < p.MaxRetries
}

// Delay returns the jittered wait before retry number n (from 0). Fixed mode
// waits Base. Exponential mode waits Base doubled n times, capped at
// MaxDelay; the jittered value is capped at MaxDelay too.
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

// RetryInfo describes one retry that is about to happen.
type RetryInfo struct {
	// Retry is the retry number, from 1.
	Retry int
	// MaxRetries is the policy limit; negative means no limit.
	MaxRetries int
	// Delay is the wait before the retry.
	Delay time.Duration
	// Err is the failure that caused the retry.
	Err error
}

// RetryPolicyOf returns the retry policy of client c. A client that does not
// report a policy gets no retries.
func RetryPolicyOf(c Client) RetryPolicy {
	if p, ok := c.(interface{ RetryPolicy() RetryPolicy }); ok {
		return p.RetryPolicy()
	}
	return RetryPolicy{}
}

// DoWithRetry performs an HTTP request with retry on transient errors.
// It retries connection errors and 408, 409, 429 and 5xx responses, but not
// other 4xx statuses, a response header timeout (ErrHeaderTimeout) or context
// cancellation. policy sets the number of retries and the wait. Before each
// retry it calls onRetry (when not nil), then waits for the Retry-After delay
// if the server sent one, otherwise for the policy delay. Retry applies only
// to getting a response; a stream that fails after the body is handed back is
// not retried here (StreamRequest retries it; see RetryableStreamError).
func DoWithRetry(ctx context.Context, hc *http.Client, policy RetryPolicy, onRetry func(RetryInfo), buildReq func() (*http.Request, error)) (*http.Response, error) {
	resp, _, err := doWithRetry(ctx, hc, policy, onRetry, 0, buildReq)
	return resp, err
}

// doWithRetry is DoWithRetry for a request that has already used retries of
// its policy's retries. It returns the number used when it ends, so
// StreamRequest can count HTTP and stream retries together.
func doWithRetry(ctx context.Context, hc *http.Client, policy RetryPolicy, onRetry func(RetryInfo), retries int, buildReq func() (*http.Request, error)) (*http.Response, int, error) {
	var lastErr error

	for ; ; retries++ {
		if ctx.Err() != nil {
			return nil, retries, ctx.Err()
		}

		req, err := buildReq()
		if err != nil {
			return nil, retries, err
		}

		resp, err := hc.Do(req)
		// retryAfter is the server's Retry-After delay, when it sent one.
		var retryAfter time.Duration
		var hasRetryAfter bool
		switch {
		case err != nil:
			// Connection-level error: retry unless the context is done.
			if ctx.Err() != nil {
				return nil, retries, ctx.Err()
			}
			if hte := headerTimeoutError(hc, err); hte != nil {
				return nil, retries, hte
			}
			lastErr = fmt.Errorf("attempt %d: %w", retries+1, err)
		case RetryableStatus(resp.StatusCode):
			// Drain a capped amount of the body and close it before retrying.
			body, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBody))
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("http %d: %s", resp.StatusCode, body)
			retryAfter, hasRetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		default:
			// 2xx or a non-retryable 4xx: the caller handles it.
			return resp, retries, nil
		}

		if !policy.Allows(retries) {
			return nil, retries, lastErr
		}
		delay := retryAfter
		if !hasRetryAfter {
			delay = policy.Delay(retries)
		}
		if onRetry != nil {
			onRetry(RetryInfo{Retry: retries + 1, MaxRetries: policy.MaxRetries, Delay: delay, Err: lastErr})
		}
		if err := sleepFn(ctx, delay); err != nil {
			return nil, retries + 1, err
		}
	}
}
