package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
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
// is not retried (see doWithRetry). The server read the request and refused
// it, so sending it again unchanged would fail the same way.
type StatusError struct {
	Prefix string
	Code   int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %d: %s", e.Prefix, e.Code, e.Body)
}

// MayRejectImages reports whether err can mean that the server does not take
// images: a 4xx response that is not retried, such as 400 Bad Request. 401, 403
// and 404 are about the key or the model name. Timeouts, connection errors, 5xx
// and the retried 4xx statuses (408, 409, 429) say nothing about the content.
func MayRejectImages(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	switch se.Code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return false
	}
	return se.Code >= 400 && se.Code < 500 && !RetryableStatus(se.Code)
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
// codes, then hands the response body to the provided pump function, which
// returns the SSE stream as a sequence of StreamEvents. One goroutine ranges
// over that sequence and sends the events on the returned channel, so the
// body is read only as fast as the events are taken. The returned channel is
// closed when the stream ends or the context is cancelled. If the body sends
// no bytes for cfg.IdleTimeout, the request is cancelled and the pump sees a
// read error wrapping ErrStreamIdle.
//
// A stream that closes without EventTurnDone or EventError ends with an
// EventError wrapping ErrStreamEndedEarly. When a retryable stream error
// (RetryableStreamError) comes before the first event, the request is sent
// again under cfg.Retry, after cfg.OnRetry is called. HTTP retries and these
// stream retries share one count. Timeouts are never retried (ADR-010).
func StreamRequest(
	ctx context.Context,
	cfg StreamConfig,
	buildReq func() (*http.Request, error),
	pump func(body io.Reader) iter.Seq[StreamEvent],
) (<-chan StreamEvent, error) {
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = DefaultIdleTimeout
	}
	s := &streamer{ctx: ctx, cfg: cfg, buildReq: buildReq, pump: pump}
	att, err := s.open()
	if err != nil {
		return nil, err
	}
	out := make(chan StreamEvent, 16)
	go s.run(att, out)
	return out, nil
}

// streamer holds the state of one StreamRequest call across its attempts.
type streamer struct {
	ctx      context.Context
	cfg      StreamConfig
	buildReq func() (*http.Request, error)
	pump     func(body io.Reader) iter.Seq[StreamEvent]
	// retries counts the retries used so far, HTTP and stream retries alike.
	retries int
}

// attempt is one response whose body is being read.
type attempt struct {
	events iter.Seq[StreamEvent]
	ir     *idleReader
	// stop stops the idle watchdog, closes the body and releases the
	// request context.
	stop func()
}

// open sends the request, with HTTP retries, and hands the response body
// to the pump.
func (s *streamer) open() (*attempt, error) {
	// reqCtx lets the idle watchdog cancel the request without cancelling
	// the caller's context.
	reqCtx, cancel := context.WithCancelCause(s.ctx)
	resp, retries, err := doWithRetry(s.ctx, s.cfg.HTTPClient, s.cfg.Retry, s.cfg.OnRetry, s.retries, func() (*http.Request, error) {
		r, err := s.buildReq()
		if err != nil {
			return nil, err
		}
		return r.WithContext(reqCtx), nil
	})
	s.retries = retries
	if err != nil {
		cancel(nil)
		return nil, fmt.Errorf("%s: http: %w", s.cfg.Prefix, err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBody))
		_ = resp.Body.Close()
		cancel(nil)
		return nil, &StatusError{Prefix: s.cfg.Prefix, Code: resp.StatusCode, Body: string(errBody)}
	}

	idle := s.cfg.IdleTimeout
	idleErr := fmt.Errorf("%s: %w: no data received for %s; raise idleTimeoutMs in the model config", s.cfg.Prefix, ErrStreamIdle, idle)
	timer := time.AfterFunc(idle, func() { cancel(idleErr) })

	ir := &idleReader{r: resp.Body, ctx: reqCtx, timer: timer, timeout: idle}
	return &attempt{
		events: s.pump(ir),
		ir:     ir,
		stop: func() {
			timer.Stop()
			_ = resp.Body.Close()
			cancel(nil)
		},
	}, nil
}

// run forwards the events of att to out, then closes out. When the stream
// fails before its first event with a retryable error, run waits and sends
// the request again while the retry policy allows.
func (s *streamer) run(att *attempt, out chan<- StreamEvent) {
	defer close(out)
	for {
		err := s.forward(att, out)
		att.stop()
		if err == nil {
			return
		}
		if !RetryableStreamError(err) || !s.cfg.Retry.Allows(s.retries) {
			s.send(out, StreamEvent{Kind: EventError, Err: err})
			return
		}
		delay := s.cfg.Retry.Delay(s.retries)
		s.retries++
		slog.Debug("llm: retrying early stream failure", "retry", s.retries, "delay", delay, "err", err)
		notifyRetry(s.ctx, s.cfg.OnRetry, RetryInfo{Retry: s.retries, MaxRetries: s.cfg.Retry.MaxRetries, Delay: delay, Err: err})
		if sleepFn(s.ctx, delay) != nil {
			return
		}
		if att, err = s.open(); err != nil {
			s.send(out, StreamEvent{Kind: EventError, Err: err})
			return
		}
	}
}

// forward sends the events of att to out until they end or ctx ends. The
// pump reads the body only when forward asks for the next event. A cancel
// ends a blocked read, because the request context is a child of ctx. A
// failure before the first event is returned without being sent, so run can
// retry it: an EventError, or events that end with none. Otherwise forward
// returns nil. Events that end after others but without EventTurnDone or
// EventError end with an EventError wrapping ErrStreamEndedEarly.
func (s *streamer) forward(att *attempt, out chan<- StreamEvent) error {
	sent := false  // an event reached out
	ended := false // EventTurnDone or EventError reached out
	for e := range att.events {
		// After a cancel, nothing is sent or retried.
		if s.ctx.Err() != nil {
			return nil
		}
		if !sent && e.Kind == EventError {
			return e.Err
		}
		// A blocked send is the consumer's delay, not server silence.
		att.ir.pause()
		if !s.send(out, e) {
			return nil
		}
		att.ir.resume()
		sent = true
		ended = ended || e.Kind == EventTurnDone || e.Kind == EventError
	}
	switch {
	case ended || s.ctx.Err() != nil:
		return nil
	case !sent:
		return ErrStreamEndedEarly
	}
	s.send(out, StreamEvent{Kind: EventError, Err: ErrStreamEndedEarly})
	return nil
}

// send sends e to out unless ctx ends first. It reports whether e was sent.
func (s *streamer) send(out chan<- StreamEvent, e StreamEvent) bool {
	if s.ctx.Err() != nil {
		return false
	}
	select {
	case out <- e:
		return true
	case <-s.ctx.Done():
		return false
	}
}
