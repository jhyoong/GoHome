// Package llmtest fakes a model client.
package llmtest

import (
	"context"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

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

func TurnDone(t testing.TB, events []common.StreamEvent) common.StreamEvent {
	t.Helper()
	if errs := Only(events, common.EventError); len(errs) > 0 {
		t.Fatalf("unexpected error event: %v", errs[0].Err)
	}
	done := Only(events, common.EventTurnDone)
	if len(done) != 1 {
		t.Fatalf("%d turn_done events, want 1", len(done))
	}
	return done[0]
}

func Only(events []common.StreamEvent, kind common.EventKind) []common.StreamEvent {
	return slices.DeleteFunc(slices.Clone(events), func(e common.StreamEvent) bool { return e.Kind != kind })
}

type Translate func(iter.Seq[common.SSEFrame]) iter.Seq[common.StreamEvent]

func CollectOpen(t testing.TB, translate Translate, frames ...common.SSEFrame) []common.StreamEvent {
	t.Helper()
	open := func(yield func(common.SSEFrame) bool) {
		for _, f := range frames {
			if !yield(f) {
				return
			}
		}
		<-t.Context().Done()
	}
	done := make(chan []common.StreamEvent, 1)
	go func() { done <- slices.Collect(translate(open)) }()
	select {
	case events := <-done:
		return events
	case <-time.After(2 * time.Second):
		t.Fatal("events still open after the reply ended")
		return nil
	}
}
