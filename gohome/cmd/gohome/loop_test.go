package main

import (
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
)

// hookFrontend is a recorderFrontend that calls onEmit after each event.
type hookFrontend struct {
	*recorderFrontend
	onEmit func(agent.Event)
}

func (h *hookFrontend) Emit(id string, ev agent.Event) {
	h.recorderFrontend.Emit(id, ev)
	if h.onEmit != nil {
		h.onEmit(ev)
	}
}

// TestRunLoop_CancelDuringImageAttach checks that a cancel issued while the
// input's images are attached (before Run starts) cancels the run: the model
// is not called, and the user message is still in the history, followed by
// the cancel marker (follow-up 69).
func TestRunLoop_CancelDuringImageAttach(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "hi"}, turnEnd("end_turn"),
	}}}
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, client)
	l.sess.SetImageDir(filepath.Join(t.TempDir(), "images"))
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	// EventUserImages is emitted on the loop goroutine right after the
	// images are attached, before Run starts: cancel there, as Esc Esc would.
	fe.onEmit = func(ev agent.Event) {
		if ev.Kind == agent.EventUserImages {
			l.loop.cancelRun()
		}
	}

	fe.input <- agent.UserInput{Text: "see " + src}
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })

	if n := fe.count(agent.EventUserImages); n != 1 {
		t.Fatalf("EventUserImages count = %d, want 1", n)
	}
	if n := len(client.Requests()); n != 0 {
		t.Errorf("model called %d times after the cancel, want 0", n)
	}
	l.stop(t)
	if len(l.sess.History) != 2 || l.sess.History[0].Role != common.RoleUser || len(l.sess.History[0].Content) != 2 ||
		l.sess.History[1].Role != common.RoleAssistant {
		t.Errorf("history = %+v, want the user message with its image, then the cancel marker", l.sess.History)
	}
}
