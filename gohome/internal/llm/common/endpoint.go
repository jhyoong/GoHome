package common

import (
	"context"
	"io"
	"iter"
	"maps"
	"net/http"
	"slices"
	"time"
)

type Endpoint struct {
	Name        string
	URL         string
	Header      http.Header
	HTTPClient  *http.Client
	Retry       RetryPolicy
	IdleTimeout time.Duration
	Pump        func(body io.Reader) iter.Seq[StreamEvent]
}

func JSONHeader(wire, custom map[string]string) http.Header {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	for _, set := range []map[string]string{wire, custom} {
		for _, k := range slices.Sorted(maps.Keys(set)) {
			h.Set(k, set[k])
		}
	}
	return h
}

func (e Endpoint) Stream(ctx context.Context, req Request, body []byte) (<-chan StreamEvent, error) {
	if req.MaxRetries != nil {
		e.Retry.MaxRetries = *req.MaxRetries
	}
	if e.IdleTimeout <= 0 {
		e.IdleTimeout = DefaultIdleTimeout
	}
	s := &streamer{Endpoint: e, ctx: ctx, body: body, onRetry: req.OnRetry}
	att, err := s.open()
	if err != nil {
		return nil, err
	}
	out := make(chan StreamEvent, 16)
	go s.run(att, out)
	return out, nil
}
