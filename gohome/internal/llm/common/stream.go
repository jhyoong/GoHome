package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

var ErrStreamIdle = errors.New("stream idle timeout")

var ErrServerTimeout = errors.New("the server or a proxy timed out")

func ServerTimeout(err error) error { return fmt.Errorf("%w: %w", ErrServerTimeout, err) }

var ErrOverloaded = errors.New("server overloaded")

var ErrStreamEndedEarly = errors.New("stream ended early")

var ErrTransient = errors.New("transient server error")

type transientError struct{ err error }

func (e transientError) Error() string   { return e.err.Error() }
func (e transientError) Unwrap() []error { return []error{e.err, ErrTransient} }

func Transient(err error) error { return transientError{err} }

// ADR-010: ErrStreamIdle is left out on purpose. The server may still be
// working on the prompt, so gohome must not send it again.
func RetryableStreamError(err error) bool {
	return errors.Is(err, ErrOverloaded) || errors.Is(err, ErrTransient) || errors.Is(err, ErrStreamEndedEarly)
}

type StatusError struct {
	Prefix string
	Code   int
	Body   string
	URL    string
}

func (e *StatusError) Error() string {
	if e.Code == http.StatusNotFound && e.URL != "" {
		return fmt.Sprintf("%s %d for %s: %s", e.Prefix, e.Code, e.URL, e.Body)
	}
	return fmt.Sprintf("%s %d: %s", e.Prefix, e.Code, e.Body)
}

func MayRejectImages(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	switch se.Code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return false
	}
	return se.Code >= 400 && se.Code < 500 && !RetryableStatus(se.Code) && !TimeoutStatus(se.Code)
}

type StreamConfig struct {
	HTTPClient  *http.Client
	Retry       RetryPolicy
	OnRetry     func(RetryInfo)
	Prefix      string
	IdleTimeout time.Duration
}

type idleReader struct {
	r       io.Reader
	ctx     context.Context
	timer   *time.Timer
	timeout time.Duration

	mu     sync.Mutex
	paused bool
}

func (ir *idleReader) pause() {
	ir.mu.Lock()
	ir.paused = true
	ir.timer.Stop()
	ir.mu.Unlock()
}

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

type streamer struct {
	ctx      context.Context
	cfg      StreamConfig
	buildReq func() (*http.Request, error)
	pump     func(body io.Reader) iter.Seq[StreamEvent]
	retries  int
}

type attempt struct {
	contentType string
	events      iter.Seq[StreamEvent]
	ir          *idleReader
	stop        func()
}

func (s *streamer) open() (*attempt, error) {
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
		errBody := readErrorBody(resp.Body)
		cancel(nil)
		err := &StatusError{Prefix: s.cfg.Prefix, Code: resp.StatusCode, Body: string(errBody), URL: resp.Request.URL.Redacted()}
		if TimeoutStatus(resp.StatusCode) {
			return nil, ServerTimeout(err)
		}
		return nil, err
	}

	idle := s.cfg.IdleTimeout
	idleErr := fmt.Errorf("%s: %w: no data received for %s; raise idleTimeoutMs in the model config", s.cfg.Prefix, ErrStreamIdle, idle)
	timer := time.AfterFunc(idle, func() { cancel(idleErr) })

	ir := &idleReader{r: resp.Body, ctx: reqCtx, timer: timer, timeout: idle}
	return &attempt{
		contentType: resp.Header.Get("Content-Type"),
		events:      s.pump(ir),
		ir:          ir,
		stop: func() {
			timer.Stop()
			_ = resp.Body.Close()
			cancel(nil)
		},
	}, nil
}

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

func (s *streamer) forward(att *attempt, out chan<- StreamEvent) error {
	sent := false
	ended := false
	for e := range att.events {
		if s.ctx.Err() != nil {
			return nil
		}
		if !sent && e.Kind == EventError {
			var notStream *notStreamError
			if errors.As(e.Err, &notStream) {
				return fmt.Errorf("%s: %w (content type %q): %s", s.cfg.Prefix, notStream,
					replyExcerpt(att.contentType), replyExcerpt(notStream.body))
			}
			return e.Err
		}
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

func CollectText(ctx context.Context, events <-chan StreamEvent) (text, stopReason string, err error) {
	var sb strings.Builder
	ended := false
	for ev := range events {
		switch ev.Kind {
		case EventTextDelta:
			sb.WriteString(ev.TextDelta)
		case EventTurnDone:
			ended, stopReason = true, ev.StopReason
		case EventError:
			return "", "", ev.Err
		}
	}
	switch {
	case ctx.Err() != nil:
		return "", "", ctx.Err()
	case !ended:
		return "", "", ErrStreamEndedEarly
	}
	return sb.String(), stopReason, nil
}

const maxReplyExcerpt = 200

func replyExcerpt(text string) string {
	text = strings.ToValidUTF8(strings.Join(strings.Fields(text), " "), "")
	text = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text)
	return strings.ToValidUTF8(text[:min(len(text), maxReplyExcerpt)], "")
}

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
