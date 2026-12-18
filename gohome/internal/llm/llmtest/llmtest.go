// Package llmtest holds a scripted fake LLM client for tests.
package llmtest

import (
	"context"
	"sync"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Client is a fake common.Client. Each call to Stream records the request
// and returns the next event list in Turns. After Turns run out, a call fails
// with Err when Err is set, and otherwise returns Events (empty by default).
// It is safe for concurrent use.
type Client struct {
	Turns  [][]common.StreamEvent
	Events []common.StreamEvent
	Err    error

	mu       sync.Mutex
	requests []common.Request
}

// Stream records req and returns the scripted events.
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

// Requests returns a copy of every request passed to Stream, in order.
func (c *Client) Requests() []common.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]common.Request(nil), c.requests...)
}

// Last returns the most recent request, or the zero Request if none.
func (c *Client) Last() common.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.requests) == 0 {
		return common.Request{}
	}
	return c.requests[len(c.requests)-1]
}

// blocking is the fake client returned by Blocking.
type blocking struct {
	ctx     context.Context
	once    sync.Once
	started chan struct{}
}

// Blocking returns a client whose stream sends one "partial" text delta and
// then stays open, so a test can cancel the run while the turn is mid-stream.
// The stream closes only when the test ends, not when the request context is
// cancelled, so the caller must see its own context end first. The started
// channel is closed on the first Stream call.
func Blocking(t testing.TB) (common.Client, <-chan struct{}) {
	t.Helper()
	c := &blocking{ctx: t.Context(), started: make(chan struct{})}
	return c, c.started
}

// Stream sends one delta and keeps the stream open until the test ends.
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
