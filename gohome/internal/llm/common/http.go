package common

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// Default timeouts for LLM HTTP requests. There is no total request timeout,
// because a long streamed answer can legitimately run for many minutes.
const (
	// DefaultResponseHeaderTimeout bounds the wait for response headers
	// after the request is sent.
	DefaultResponseHeaderTimeout = 5 * time.Minute
	// DefaultIdleTimeout bounds the gap between bytes on a streamed body.
	DefaultIdleTimeout = 5 * time.Minute
)

// ErrHeaderTimeout is wrapped by the error returned when the endpoint sends
// no response headers within the header timeout. It is not retried: the
// server may still be working on the prompt, and a retry would send it again.
var ErrHeaderTimeout = errors.New("response header timeout")

// NewHTTPClient returns an HTTP client whose transport waits at most
// headerTimeout for response headers. Zero or less means
// DefaultResponseHeaderTimeout. Client.Timeout is left at zero so long
// streams are not cut off; StreamRequest applies an idle-read watchdog instead.
func NewHTTPClient(headerTimeout time.Duration) *http.Client {
	if headerTimeout <= 0 {
		headerTimeout = DefaultResponseHeaderTimeout
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: tr}
}

// headerTimeoutError returns an error wrapping ErrHeaderTimeout when err is
// the transport's response header timeout, or nil otherwise.
func headerTimeoutError(hc *http.Client, err error) error {
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() || !strings.Contains(err.Error(), "timeout awaiting response headers") {
		return nil
	}
	after := ""
	if tr, ok := hc.Transport.(*http.Transport); ok && tr.ResponseHeaderTimeout > 0 {
		after = " within " + tr.ResponseHeaderTimeout.String()
	}
	return fmt.Errorf("%w: the endpoint sent no response headers%s (it may be slow or still busy); raise headerTimeoutMs in the model config", ErrHeaderTimeout, after)
}
