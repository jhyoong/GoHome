// Package llmtest fakes a model client.
package llmtest

import (
	"context"
	"sync"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Client struct {
	Turns  [][]common.StreamEvent
	Events []common.StreamEvent
	Err    error

	mu       sync.Mutex
	requests []common.Request
}

func (c *Client) Stream(_ context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.requests)
	c.requests = append(c.requests, req)
	events := c.Events
	switch {
	case n < len(c.Turns):
		events = c.Turns[n]
	case c.Err != nil:
		return nil, c.Err
	}
	ch := make(chan common.StreamEvent, len(events))
	for _, ev := range events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

func (c *Client) Requests() []common.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]common.Request(nil), c.requests...)
}

func (c *Client) Last() common.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.requests) == 0 {
		return common.Request{}
	}
	return c.requests[len(c.requests)-1]
}

type blocking struct {
	ctx     context.Context
	once    sync.Once
	started chan struct{}
}

func Blocking(t testing.TB) (common.Client, <-chan struct{}) {
	t.Helper()
	c := &blocking{ctx: t.Context(), started: make(chan struct{})}
	return c, c.started
}

func (c *blocking) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 1)
	ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "partial"}
	go func() {
		<-c.ctx.Done()
		close(ch)
	}()
	c.once.Do(func() { close(c.started) })
	return ch, nil
}
