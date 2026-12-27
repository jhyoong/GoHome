// Package openai speaks the OpenAI wire format.
package openai

import (
	"context"
	"fmt"
	"io"
	"iter"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Client struct {
	endpoint common.Endpoint
	model    string
	body     bodyOptions
}

func New(e config.ModelConfig, apiKey string, retry common.RetryPolicy) *Client {
	wire := map[string]string{}
	if apiKey != "" {
		wire["Authorization"] = "Bearer " + apiKey
	}
	return &Client{
		endpoint: common.Endpoint{
			Name:        "openai",
			URL:         strings.TrimRight(e.BaseURL, "/") + "/chat/completions",
			Header:      common.JSONHeader(wire, e.Headers),
			HTTPClient:  common.NewHTTPClient(time.Duration(e.HeaderTimeoutMs) * time.Millisecond),
			Retry:       retry,
			IdleTimeout: time.Duration(e.IdleTimeoutMs) * time.Millisecond,
			Pump:        pumpEvents,
		},
		model: e.ModelName,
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
	body, err := buildOpenAIBody(req, c.body)
	if err != nil {
		return nil, fmt.Errorf("openai: build body: %w", err)
	}
	return c.endpoint.Stream(ctx, req, body)
}

func pumpEvents(body io.Reader) iter.Seq[common.StreamEvent] {
	return translateEvents(common.SSEFrames(body))
}
