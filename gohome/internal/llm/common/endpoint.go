package common

import (
	"bytes"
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
	retry := e.Retry
	if req.MaxRetries != nil {
		retry.MaxRetries = *req.MaxRetries
	}
	return StreamRequest(ctx, StreamConfig{
		HTTPClient:  e.HTTPClient,
		Retry:       retry,
		OnRetry:     req.OnRetry,
		IdleTimeout: e.IdleTimeout,
		Prefix:      e.Name,
	}, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, e.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header = e.Header.Clone()
		return r, nil
	}, e.Pump)
}
