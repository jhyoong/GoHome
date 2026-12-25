package anthropic

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestPumpEvents_CRLF(t *testing.T) {
	in := "event: message_stop\r\ndata: {\"type\":\"message_stop\"}\r\n\r\n"
	events := slices.Collect(pumpEvents(strings.NewReader(in)))
	if len(events) != 1 || events[0].Kind != common.EventTurnDone {
		t.Fatalf("got %+v, want one EventTurnDone", events)
	}
}

func TestPumpEvents_ReadErrorKeepsType(t *testing.T) {
	idle := fmt.Errorf("anthropic: %w", common.ErrStreamIdle)
	body := io.MultiReader(
		strings.NewReader("event: ping\ndata: {}\n\n"),
		iotest.ErrReader(idle),
	)
	events := slices.Collect(pumpEvents(body))
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("got %+v, want one EventError", events)
	}
	if !errors.Is(events[0].Err, common.ErrStreamIdle) {
		t.Errorf("err = %v, want it to wrap ErrStreamIdle", events[0].Err)
	}
}

func TestPumpEvents_NoEventLines(t *testing.T) {
	in := `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}` + "\n\n" +
		`data: {"type":"message_stop"}` + "\n\n"
	events := slices.Collect(pumpEvents(strings.NewReader(in)))
	if len(events) != 2 || events[0].TextDelta != "hi" || events[1].Kind != common.EventTurnDone {
		t.Fatalf("got %+v, want a text delta then EventTurnDone", events)
	}
}
