// Package anthropic speaks the Anthropic wire format.
package anthropic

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

const APIVersion = "2023-06-01"

type Client struct {
	endpoint    common.Endpoint
	model       string
	promptCache bool
}

func APIBase(baseURL string) string {
	return strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1")
}

func New(e config.ModelConfig, apiKey string, retry common.RetryPolicy) *Client {
	wire := map[string]string{"Anthropic-Version": APIVersion}
	if apiKey != "" {
		wire["X-API-Key"] = apiKey
	}
	return &Client{
		endpoint: common.Endpoint{
			Name:        "anthropic",
			URL:         APIBase(e.BaseURL) + "/v1/messages",
			Header:      common.JSONHeader(wire, e.Headers),
			HTTPClient:  common.NewHTTPClient(time.Duration(e.HeaderTimeoutMs) * time.Millisecond),
			Retry:       retry,
			IdleTimeout: time.Duration(e.IdleTimeoutMs) * time.Millisecond,
			Pump:        pumpEvents,
		},
		model:       e.ModelName,
		promptCache: e.PromptCache,
	}
}

func (c *Client) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	if req.Model == "" {
		req.Model = c.model
	}
	body, err := buildAnthropicBody(req, c.promptCache)
	if err != nil {
		return nil, fmt.Errorf("anthropic: build body: %w", err)
	}
	return c.endpoint.Stream(ctx, req, body)
}

func pumpEvents(body io.Reader) iter.Seq[common.StreamEvent] {
	return translateEvents(common.SSEFrames(body))
}
