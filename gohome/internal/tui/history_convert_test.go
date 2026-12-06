package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestHistoryToTimeline_UserMessage(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "hello world"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Kind != KindUser || got[0].Text != "hello world" {
		t.Errorf("got %+v", got[0])
	}
}

func TestHistoryToTimeline_AssistantTextAndThinking(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "let me think"},
			{Kind: common.BlockText, Text: "here is the answer"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Kind != KindThinking || got[0].Text != "let me think" {
		t.Errorf("thinking entry: %+v", got[0])
	}
	if !got[0].Expanded {
		t.Errorf("thinking Expanded = %v, want true", got[0].Expanded)
	}
	if got[1].Kind != KindAssistant || got[1].Text != "here is the answer" {
		t.Errorf("assistant entry: %+v", got[1])
	}
}

func TestHistoryToTimeline_ToolUseAndResult(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolName: "shell", ToolUseID: "t1", InputJSON: `{"cmd":"ls"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "file.go", IsError: false},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 (tool use + result merged)", len(got))
	}
	if got[0].Kind != KindTool || got[0].ToolName != "shell" {
		t.Errorf("tool entry: %+v", got[0])
	}
	if got[0].Text != `{"cmd":"ls"}` {
		t.Errorf("tool input: %q", got[0].Text)
	}
	if got[0].ToolResult != "file.go" {
		t.Errorf("tool result: %q", got[0].ToolResult)
	}
	if got[0].Status != "success" {
		t.Errorf("tool status: %q", got[0].Status)
	}
}

func TestHistoryToTimeline_ToolError(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolName: "shell", ToolUseID: "t2", InputJSON: `{"cmd":"fail"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "t2", ResultText: "command not found", IsError: true},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Status != "error" {
		t.Errorf("status = %q, want error", got[0].Status)
	}
}

func TestHistoryToTimeline_MultipleUserBlocks(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "line one"},
			{Kind: common.BlockText, Text: "line two"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Text != "line one\nline two" {
		t.Errorf("text = %q", got[0].Text)
	}
}

func TestHistoryToTimeline_Empty(t *testing.T) {
	got := historyToTimeline(nil)
	if len(got) != 0 {
		t.Fatalf("len = %d, want 0", len(got))
	}
}

func TestHistoryToTimeline_FullConversation(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "fix the bug"},
		}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "analyzing"},
			{Kind: common.BlockText, Text: "I see the issue"},
			{Kind: common.BlockToolUse, ToolName: "edit", ToolUseID: "t1", InputJSON: `{"file":"main.go"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "ok"},
		}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockText, Text: "Fixed it"},
		}},
	}
	got := historyToTimeline(msgs)
	// Expected: user, thinking, assistant, tool(merged), assistant
	if len(got) != 5 {
		t.Fatalf("len = %d, want 5", len(got))
	}
	kinds := make([]string, len(got))
	for i, e := range got {
		kinds[i] = e.Kind
	}
	want := []string{KindUser, KindThinking, KindAssistant, KindTool, KindAssistant}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("entry[%d].Kind = %q, want %q", i, kinds[i], want[i])
		}
	}
	if got[3].ToolResult != "ok" {
		t.Errorf("tool result not merged: %q", got[3].ToolResult)
	}
	if !got[1].Expanded {
		t.Errorf("thinking Expanded = %v, want true", got[1].Expanded)
	}
}

func TestHistoryToTimeline_ThinkingWithSignatureExpanded(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "reasoning", Signature: "sig-xyz"},
			{Kind: common.BlockText, Text: "answer"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Kind != KindThinking {
		t.Errorf("kind = %q, want %q", got[0].Kind, KindThinking)
	}
	if !got[0].Expanded {
		t.Error("thinking with signature should be fully shown on resume")
	}
}

func TestHistoryToTimeline_ThinkingWithoutSignatureExpanded(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "openai reasoning"},
			{Kind: common.BlockText, Text: "answer"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if !got[0].Expanded {
		t.Error("thinking without signature should be fully shown on resume")
	}
}

func TestHistoryToTimeline_MultipleToolCallsMatchByID(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolName: "shell", ToolUseID: "tc1", InputJSON: `{"cmd":"ls"}`},
			{Kind: common.BlockToolUse, ToolName: "read", ToolUseID: "tc2", InputJSON: `{"path":"foo.go"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "tc1", ResultText: "ls-output"},
			{Kind: common.BlockToolResult, ToolUseID: "tc2", ResultText: "read-output"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ToolName != "shell" || got[0].ToolResult != "ls-output" {
		t.Errorf("tool[0]: name=%q result=%q, want shell/ls-output", got[0].ToolName, got[0].ToolResult)
	}
	if got[1].ToolName != "read" || got[1].ToolResult != "read-output" {
		t.Errorf("tool[1]: name=%q result=%q, want read/read-output", got[1].ToolName, got[1].ToolResult)
	}
}

func TestHistoryToTimeline_EmptyThinkingText(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: ""},
			{Kind: common.BlockText, Text: "answer"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2 (empty thinking still produces entry)", len(got))
	}
	if got[0].Kind != KindThinking {
		t.Errorf("kind = %q, want %q", got[0].Kind, KindThinking)
	}
	if !got[0].Expanded {
		t.Error("empty thinking should be expanded on resume")
	}
}

func TestHistoryToTimeline_RedactedThinkingSkipped(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockRedactedThinking, Data: "opaque=="},
			{Kind: common.BlockText, Text: "answer"},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 || got[0].Kind != KindAssistant {
		t.Fatalf("got %+v, want only the assistant entry", got)
	}
}

func TestHistoryToTimeline_TokenLimitNotice(t *testing.T) {
	for _, reason := range []string{"max_tokens", "length"} {
		msgs := []common.Message{
			{Role: common.RoleAssistant, StopReason: reason, Content: []common.Block{
				{Kind: common.BlockText, Text: "cut off"},
			}},
			{Role: common.RoleAssistant, StopReason: "end_turn", Content: []common.Block{
				{Kind: common.BlockText, Text: "fine"},
			}},
		}
		got := historyToTimeline(msgs)
		if len(got) != 3 {
			t.Fatalf("%s: len = %d, want 3: %+v", reason, len(got), got)
		}
		if got[1].Kind != KindNotice || got[1].Text != common.TokenLimitNotice(reason) {
			t.Errorf("%s: entry 1 = %+v, want token limit notice", reason, got[1])
		}
		if !strings.HasPrefix(got[1].Text, "Response cut off:") {
			t.Errorf("%s: notice text = %q", reason, got[1].Text)
		}
		if got[2].Kind != KindAssistant {
			t.Errorf("%s: entry 2 kind = %v, want assistant", reason, got[2].Kind)
		}
	}
}

func TestHistoryToTimelineCapsToolOutput(t *testing.T) {
	big := strings.Repeat("x", 200*1024)
	msgs := []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{}`}}},
		{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: big}}},
		{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "orphan", ResultText: big}}},
	}
	n := 0
	for _, e := range historyToTimeline(msgs) {
		if e.Kind != KindTool {
			continue
		}
		n++
		if len(e.ToolResult) > maxDisplayToolOutput+100 {
			t.Errorf("ToolResult len = %d", len(e.ToolResult))
		}
	}
	if n != 2 {
		t.Errorf("tool entries = %d, want 2", n)
	}
}
