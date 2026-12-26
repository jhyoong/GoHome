// Package openai speaks the OpenAI wire format.
package openai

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

type Client struct {
	base    string
	apiKey  string
	model   string
	headers map[string]string
	hc      *http.Client
	retry   common.RetryPolicy
	idle    time.Duration
	body    bodyOptions
}

func New(e config.ModelConfig, apiKey string, retry common.RetryPolicy) *Client {
	return &Client{
		base:    strings.TrimRight(e.BaseURL, "/"),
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

func (c *Client) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	if req.Model == "" {
		req.Model = c.model
	}

	retry := c.retry
	if req.MaxRetries != nil {
		retry.MaxRetries = *req.MaxRetries
	}

	body, err := buildOpenAIBody(req, c.body)
	if err != nil {
		return nil, fmt.Errorf("openai: build body: %w", err)
	}

	return common.StreamRequest(ctx, common.StreamConfig{
		HTTPClient:  c.hc,
		Retry:       retry,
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

func pumpEvents(body io.Reader) iter.Seq[common.StreamEvent] {
	return translateEvents(common.SSEFrames(body))
}
