package tui

import (
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const wrongKeyResult = `not run: unknown key "taks". Call the tool again.`

func skippedReason(m *Model) string {
	_, reason := m.subagentStateOf("main", &m.sessions["main"].Timeline[0])
	return reason
}

func TestWrongKeySubagentShowsItsError(t *testing.T) {
	m := New(nil, "main")
	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "t1", InputJSON: `{"taks":"a"}`})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "t1", Content: wrongKeyResult, IsError: true}})
	if got, want := skippedReason(m), firstLineReason(wrongKeyResult); got != want {
		t.Errorf("reason = %q, want %q", got, want)
	}
}

func skipHistory(result common.Block) []common.Message {
	result.Kind, result.ToolUseID, result.IsError = common.BlockToolResult, "t1", true
	return []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "subagent", InputJSON: `{"task":"a"}`}}},
		{Role: common.RoleTool, Content: []common.Block{result}},
	}
}

func TestSkipReasonAfterResume(t *testing.T) {
	for _, c := range []struct {
		name   string
		result common.Block
		want   string
	}{
		{"with a kind", common.Block{ResultText: "any text", Skip: common.SkipSteered}, "steered before it started"},
		{"old session", common.Block{ResultText: "skipped: cancelled\nmore"}, "skipped: cancelled"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := New(nil, "main")
			m.LoadResumedSession("main", skipHistory(c.result), nil)
			if got := skippedReason(m); got != c.want {
				t.Errorf("reason = %q, want %q", got, c.want)
			}
		})
	}
}
