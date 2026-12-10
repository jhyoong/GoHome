package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// ErrStreamIdle is wrapped by the read error returned when a streamed
// response body sends no bytes for the idle timeout.
var ErrStreamIdle = errors.New("stream idle timeout")

// ErrOverloaded is wrapped by the error returned when the server reports an
// overloaded error inside the stream. It is worth retrying before any
// content has arrived.
var ErrOverloaded = errors.New("server overloaded")

// ErrStreamEndedEarly is returned when a stream closes before the response is
// reported as complete.
var ErrStreamEndedEarly = errors.New("stream ended early")

// ErrTransient marks an error that the server reports inside the stream and
// that is worth retrying, such as a rate limit or an internal server error.
// Use Transient to mark an error.
var ErrTransient = errors.New("transient server error")

// transientError keeps the message of err and also matches ErrTransient.
type transientError struct{ err error }

func (e transientError) Error() string   { return e.err.Error() }
func (e transientError) Unwrap() []error { return []error{e.err, ErrTransient} }

// Transient marks err as a transient server error. The message is unchanged.
func Transient(err error) error { return transientError{err} }

// RetryableStreamError reports whether a stream error is worth retrying when
// nothing from the stream has been shown yet: an overloaded or other
// transient server error, or a stream that ended early. An idle timeout is
// not retried, for the same reason as a header timeout: the server may still
// be working on the prompt. See ADR-010 in docs/ADR.md before changing this.
func RetryableStreamError(err error) bool {
	return errors.Is(err, ErrOverloaded) || errors.Is(err, ErrTransient) || errors.Is(err, ErrStreamEndedEarly)
}

// StatusError is returned when the server answers with an error status that
// is not retried (see DoWithRetry). The server read the request and refused
// it, so sending it again unchanged would fail the same way.
type StatusError struct {
	Prefix string
	Code   int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %d: %s", e.Prefix, e.Code, e.Body)
}

// IsRejected reports whether err is a 4xx response that is not retried, such
// as 400 Bad Request. Timeouts, connection errors, 5xx and the retried 4xx
// statuses (408, 409, 429) are not rejections.
func IsRejected(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code >= 400 && se.Code < 500 && !RetryableStatus(se.Code)
}

// StreamConfig holds the shared configuration for streaming HTTP requests.
type StreamConfig struct {
	HTTPClient *http.Client
	Retry      RetryPolicy
	// OnRetry, when not nil, is called before each retry.
	OnRetry func(RetryInfo)
	Prefix  string
	// IdleTimeout cancels the request when the response body sends no bytes
	// for this long. Zero means DefaultIdleTimeout.
	IdleTimeout time.Duration
}

// idleReader resets an idle timer on every read that returns data. When the
// timer fires, the request context is cancelled with an ErrStreamIdle cause,
// and the reader reports that cause instead of a bare "context canceled".
//
// While paused (the consumer is slow), the timer stays stopped so a blocked
// consumer is not mistaken for server silence.
type idleReader struct {
	r       io.Reader
	ctx     context.Context
	timer   *time.Timer
	timeout time.Duration

	mu     sync.Mutex
	paused bool
}

// pause stops the idle timer until resume is called.
func (ir *idleReader) pause() {
	ir.mu.Lock()
	ir.paused = true
	ir.timer.Stop()
	ir.mu.Unlock()
}

// resume restarts the idle timer.
func (ir *idleReader) resume() {
	ir.mu.Lock()
	ir.paused = false
	ir.timer.Reset(ir.timeout)
	ir.mu.Unlock()
}

func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.mu.Lock()
		if !ir.paused {
			ir.timer.Reset(ir.timeout)
		}
		ir.mu.Unlock()
	}
	if err != nil {
		if cause := context.Cause(ir.ctx); errors.Is(cause, ErrStreamIdle) {
			err = cause
		}
	}
	return n, err
}

// StreamRequest performs an HTTP request with retry, checks for error status
// codes, then hands the response body to the provided pump function which
// parses the SSE stream into StreamEvents. The returned channel is closed
// when the pump finishes or the context is cancelled. If the body sends no
// bytes for cfg.IdleTimeout, the request is cancelled and the pump sees a
// read error wrapping ErrStreamIdle.
func StreamRequest(
	ctx context.Context,
	cfg StreamConfig,
	buildReq func() (*http.Request, error),
	pump func(ctx context.Context, body io.Reader) <-chan StreamEvent,
) (<-chan StreamEvent, error) {
	idle := cfg.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}

	// reqCtx lets the idle watchdog cancel the request without cancelling
	// the caller's context.
	reqCtx, cancel := context.WithCancelCause(ctx)
	resp, err := DoWithRetry(ctx, cfg.HTTPClient, cfg.Retry, cfg.OnRetry, func() (*http.Request, error) {
		r, err := buildReq()
		if err != nil {
			return nil, err
		}
		return r.WithContext(reqCtx), nil
	})
	if err != nil {
		cancel(nil)
		return nil, fmt.Errorf("%s: http: %w", cfg.Prefix, err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBody))
		_ = resp.Body.Close()
		cancel(nil)
		return nil, &StatusError{Prefix: cfg.Prefix, Code: resp.StatusCode, Body: string(errBody)}
	}

	idleErr := fmt.Errorf("%s: %w: no data received for %s; raise idleTimeoutMs in the model config", cfg.Prefix, ErrStreamIdle, idle)
	timer := time.AfterFunc(idle, func() { cancel(idleErr) })

	ir := &idleReader{r: resp.Body, ctx: reqCtx, timer: timer, timeout: idle}
	events := pump(ctx, ir)

	out := make(chan StreamEvent, 16)
	go func() {
		// Stop the watchdog and release reqCtx however the stream ends.
		defer cancel(nil)
		defer timer.Stop()
		defer func() { _ = resp.Body.Close() }()
		defer close(out)

		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-events:
				if !ok {
					return
				}
				// A blocked send is the consumer's delay, not server silence.
				ir.pause()
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
				ir.resume()
			}
		}
	}()

	return out, nil
}
