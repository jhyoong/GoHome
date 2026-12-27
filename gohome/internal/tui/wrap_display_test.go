package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestWrappedRowsKeepTheIndentOfTheirLine(t *testing.T) {
	text := "if ok:\n    " + strings.Repeat("word ", 20) + "end"
	for _, kind := range []string{KindUser, KindThinking} {
		lines := renderOne(TimelineEntry{Kind: kind, Text: text, Expanded: true}, 50)
		if len(lines) < 4 {
			t.Fatalf("%s: not wrapped: %q", kind, lines)
		}
		for _, l := range lines[1:] {
			if got := StripAnsi(l); !strings.HasPrefix(got, margin+"  "+"    word") {
				t.Errorf("%s: row %q lacks the indent", kind, got)
			}
			if VisualWidth(l) > 50 {
				t.Errorf("%s: row is %d wide", kind, VisualWidth(l))
			}
		}
	}
}

func TestWrapKeepIndentDeepIndent(t *testing.T) {
	deep := strings.Repeat(" ", 30)
	if got := wrapKeepIndent(deep+"short", 40); !slices.Equal(got, []string{deep + "short"}) {
		t.Errorf("a line that fits changed: %q", got)
	}
	got := wrapKeepIndent(deep+strings.Repeat("word ", 8), 40)
	if !strings.HasPrefix(got[0], "[30 spaces] word") || len(got) > 2 {
		t.Errorf("deep indent: %q", got)
	}
}

func TestProgressBarShowsItsLastState(t *testing.T) {
	const out = "start\r\n 10%\r 50%\r100%\r\nblank\r\x1b[K\n1/2\r2/2\r"
	const want = "start\n100%\n\n2/2"
	m := New(nil, "main")
	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "shell", ToolCallID: "t1", InputJSON: `{"command":"x"}`})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "t1", Content: out}})
	if got := m.mainSession().Timeline[0].ToolResult; got != want {
		t.Errorf("live: %q, want %q", got, want)
	}
	resumed := historyToTimeline([]common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{}`}}},
		{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: out}}},
	})
	if got := resumed[0].ToolResult; got != want {
		t.Errorf("resumed: %q, want %q", got, want)
	}
}

func TestViewerParkedCallMarksLineBreaks(t *testing.T) {
	m, _ := viewerModel(t, ViewerStatus{State: ViewerParked, ParkedCall: CallSummary("shell", `{"command":"cd x\nrm y"}`)})
	requireView(t, m, `Waiting for you: shell: cd x\nrm y`)
}
