// Package anthropic speaks the Anthropic wire format.
package anthropic

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const APIVersion = "2023-06-01"

type Client struct {
	base        string
	apiKey      string
	model       string
	headers     map[string]string
	hc          *http.Client
	retry       common.RetryPolicy
	idle        time.Duration
	promptCache bool
}

func APIBase(baseURL string) string {
	return strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1")
}

func New(e config.ModelConfig, apiKey string, retry common.RetryPolicy) *Client {
	return &Client{
		base:        APIBase(e.BaseURL),
		apiKey:      apiKey,
		model:       e.ModelName,
		headers:     e.Headers,
		hc:          common.NewHTTPClient(time.Duration(e.HeaderTimeoutMs) * time.Millisecond),
		retry:       retry,
		idle:        time.Duration(e.IdleTimeoutMs) * time.Millisecond,
		promptCache: e.PromptCache,
	}
}

func (c *Client) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	if req.Model == "" {
		req.Model = c.model
	}

	retry := c.retry
	if req.MaxRetries != nil {
		retry.MaxRetries = *req.MaxRetries
	}

	body, err := buildAnthropicBody(req, c.promptCache)
	if err != nil {
		return nil, fmt.Errorf("anthropic: build body: %w", err)
	}

	return common.StreamRequest(ctx, common.StreamConfig{
		HTTPClient:  c.hc,
		Retry:       retry,
		OnRetry:     req.OnRetry,
		IdleTimeout: c.idle,
		Prefix:      "anthropic",
	}, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/messages", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Anthropic-Version", APIVersion)
		if c.apiKey != "" {
			r.Header.Set("X-API-Key", c.apiKey)
		}
		for k, v := range c.headers {
			r.Header.Set(k, v)
		}
		return r, nil
	}, pumpEvents)
}

func pumpEvents(body io.Reader) iter.Seq[common.StreamEvent] {
	return translateEvents(common.SSEFrames(body))
}
