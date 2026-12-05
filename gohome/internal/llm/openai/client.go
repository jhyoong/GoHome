package openai

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Client implements common.Client for the OpenAI chat completions API.
type Client struct {
	base    string
	apiKey  string
	model   string
	headers map[string]string
	hc      *http.Client
	retry   common.RetryPolicy
	// idle is the stream idle timeout; zero means common.DefaultIdleTimeout.
	idle time.Duration
	// body holds the model config settings that shape the request body.
	body bodyOptions
}

// New creates a Client from a ModelConfig and resolved API key.
func New(e config.ModelConfig, apiKey string, retry common.RetryPolicy) *Client {
	return &Client{
		base:    e.BaseURL,
		apiKey:  apiKey,
		model:   e.ModelName,
		headers: e.Headers,
		hc:      common.NewHTTPClient(time.Duration(e.HeaderTimeoutMs) * time.Millisecond),
		retry:   retry,
		idle:    time.Duration(e.IdleTimeoutMs) * time.Millisecond,

		body: bodyOptions{
			maxTokensField:  e.MaxTokensField,
			thinkingOffFlag: e.ChatTemplateEnableThinking,
		},
	}
}

// RetryPolicy returns the client's retry policy.
func (c *Client) RetryPolicy() common.RetryPolicy { return c.retry }

// policy returns the retry policy for req: its own when set, else the
// client's.
func (c *Client) policy(req common.Request) common.RetryPolicy {
	if req.Retry != nil {
		return *req.Retry
	}
	return c.retry
}

// Stream sends req to the OpenAI chat completions endpoint and returns a
// channel of StreamEvent values. It delegates to common.StreamRequest for
// retry, error handling, and goroutine management.
func (c *Client) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	if req.Model == "" {
		req.Model = c.model
	}

	body, err := buildOpenAIBody(req, c.body)
	if err != nil {
		return nil, fmt.Errorf("openai: build body: %w", err)
	}

	return common.StreamRequest(ctx, common.StreamConfig{
		HTTPClient:  c.hc,
		Retry:       c.policy(req),
		OnRetry:     req.OnRetry,
		IdleTimeout: c.idle,
		Prefix:      "openai",
	}, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		if c.apiKey != "" {
			r.Header.Set("Authorization", "Bearer "+c.apiKey)
		}
		for k, v := range c.headers {
			r.Header.Set(k, v)
		}
		return r, nil
	}, pumpEvents)
}

// pumpEvents wires parseSSE -> translateEvents for the OpenAI SSE stream.
func pumpEvents(ctx context.Context, body io.Reader) <-chan common.StreamEvent {
	frames := parseSSE(ctx, body)
	return translateEvents(ctx, frames)
}
