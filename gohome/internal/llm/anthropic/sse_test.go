package anthropic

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

func TestPumpEvents_CRLF(t *testing.T) {
	in := "event: message_stop\r\ndata: {\"type\":\"message_stop\"}\r\n\r\n"
	events := collectEvents(pumpEvents(context.Background(), strings.NewReader(in)))
	if len(events) != 1 || events[0].Kind != common.EventTurnDone {
		t.Fatalf("got %+v, want one EventTurnDone", events)
	}
}

// A read error reaches the caller with its type, so an idle timeout is not
// mistaken for another error (ADR-010).
func TestPumpEvents_ReadErrorKeepsType(t *testing.T) {
	idle := fmt.Errorf("anthropic: %w", common.ErrStreamIdle)
	body := io.MultiReader(
		strings.NewReader("event: ping\ndata: {}\n\n"),
		iotest.ErrReader(idle),
	)
	events := collectEvents(pumpEvents(context.Background(), body))
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("got %+v, want one EventError", events)
	}
	if !errors.Is(events[0].Err, common.ErrStreamIdle) {
		t.Errorf("err = %v, want it to wrap ErrStreamIdle", events[0].Err)
	}
}
