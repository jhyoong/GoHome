package openai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const textChunk = `{"choices":[{"index":0,"delta":{"content":"x"},"finish_reason":null}]}`

// Data after [DONE] is not read.
func TestPumpEvents_CRLFAndDone(t *testing.T) {
	in := "data: " + textChunk + "\r\n\r\ndata: [DONE]\r\n\r\ndata: after\r\n\r\n"
	events := collectEvents(pumpEvents(context.Background(), strings.NewReader(in)))
	if len(events) != 2 || events[0].Kind != common.EventTextDelta || events[1].Kind != common.EventTurnDone {
		t.Fatalf("got %+v, want a text delta then EventTurnDone", events)
	}
}

func TestPumpEvents_SkipsEventsWithoutData(t *testing.T) {
	in := "event: ping\n\ndata: " + textChunk + "\n\ndata: [DONE]\n\n"
	events := collectEvents(pumpEvents(context.Background(), strings.NewReader(in)))
	if len(events) != 2 || events[0].Kind != common.EventTextDelta {
		t.Fatalf("got %+v, want a text delta then EventTurnDone", events)
	}
}

func TestPumpEvents_DoneWithTrailingSpace(t *testing.T) {
	in := "data: [DONE] \n\ndata: after\n\n"
	events := collectEvents(pumpEvents(context.Background(), strings.NewReader(in)))
	if len(events) != 1 || events[0].Kind != common.EventTurnDone {
		t.Fatalf("got %+v, want one EventTurnDone", events)
	}
}

// A read error reaches the caller with its type (ADR-010).
func TestPumpEvents_ReadErrorKeepsType(t *testing.T) {
	idle := fmt.Errorf("openai: %w", common.ErrStreamIdle)
	body := io.MultiReader(strings.NewReader("data: "+textChunk+"\n\n"), iotest.ErrReader(idle))
	events := collectEvents(pumpEvents(context.Background(), body))
	if len(events) != 2 || events[1].Kind != common.EventError {
		t.Fatalf("got %+v, want a text delta then EventError", events)
	}
	if !errors.Is(events[1].Err, common.ErrStreamIdle) {
		t.Errorf("err = %v, want it to wrap ErrStreamIdle", events[1].Err)
	}
}
