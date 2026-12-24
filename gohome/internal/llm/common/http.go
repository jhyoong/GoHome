package common

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultResponseHeaderTimeout = 5 * time.Minute
	DefaultIdleTimeout           = 5 * time.Minute
)

var ErrHeaderTimeout = errors.New("response header timeout")

func NewHTTPClient(headerTimeout time.Duration) *http.Client {
	if headerTimeout <= 0 {
		headerTimeout = DefaultResponseHeaderTimeout
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: tr}
}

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
