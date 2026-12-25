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
		if got[1].Kind != KindNotice || got[1].Text != common.StopNotice(reason) {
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

func TestHistoryToTimeline_StopNotice(t *testing.T) {
	cases := []struct {
		reason string
		want   string
	}{
		{"content_filter", "Response cut off: a content filter"},
		{"made_up", "The model stopped for a reason"},
		{"", ""},
		{"cancelled", ""},
		{"error", ""},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			got := historyToTimeline([]common.Message{{Role: common.RoleAssistant, StopReason: tc.reason, Content: []common.Block{
				{Kind: common.BlockText, Text: "text"},
			}}})
			if tc.want == "" {
				if len(got) != 1 {
					t.Fatalf("got %+v, want only the reply", got)
				}
				return
			}
			if len(got) != 2 || got[1].Kind != KindNotice || !strings.HasPrefix(got[1].Text, tc.want) {
				t.Errorf("got %+v, want the reply and a notice %q", got, tc.want)
			}
		})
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

func TestHistoryToTimeline_ThinkingAndText(t *testing.T) {
	for _, c := range []struct {
		name  string
		block common.Block
	}{
		{"plain", common.Block{Kind: common.BlockThinking, Text: "let me think"}},
		{"with signature", common.Block{Kind: common.BlockThinking, Text: "reasoning", Signature: "sig-xyz"}},
		{"without signature", common.Block{Kind: common.BlockThinking, Text: "openai reasoning"}},
		{"empty text still makes an entry", common.Block{Kind: common.BlockThinking, Text: ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := historyToTimeline([]common.Message{{Role: common.RoleAssistant, Content: []common.Block{
				c.block,
				{Kind: common.BlockText, Text: "here is the answer"},
			}}})
			if len(got) != 2 {
				t.Fatalf("len = %d, want 2", len(got))
			}
			if got[0].Kind != KindThinking || got[0].Text != c.block.Text {
				t.Errorf("thinking entry: %+v", got[0])
			}
			if !got[0].Expanded {
				t.Errorf("thinking Expanded = %v, want true", got[0].Expanded)
			}
			if got[1].Kind != KindAssistant || got[1].Text != "here is the answer" {
				t.Errorf("assistant entry: %+v", got[1])
			}
		})
	}
}

func TestHistoryToTimeline_ToolUseAndResult(t *testing.T) {
	for _, c := range []struct {
		name       string
		result     string
		isError    bool
		wantStatus string
	}{
		{"success", "file.go", false, "success"},
		{"error", "command not found", true, "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := historyToTimeline([]common.Message{
				{Role: common.RoleAssistant, Content: []common.Block{
					{Kind: common.BlockToolUse, ToolName: "shell", ToolUseID: "t1", InputJSON: `{"cmd":"ls"}`},
				}},
				{Role: common.RoleTool, Content: []common.Block{
					{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: c.result, IsError: c.isError},
				}},
			})
			if len(got) != 1 {
				t.Fatalf("len = %d, want 1 (tool use + result merged)", len(got))
			}
			if got[0].Kind != KindTool || got[0].ToolName != "shell" {
				t.Errorf("tool entry: %+v", got[0])
			}
			if got[0].Text != `{"cmd":"ls"}` {
				t.Errorf("tool input: %q", got[0].Text)
			}
			if got[0].ToolResult != c.result {
				t.Errorf("tool result: %q", got[0].ToolResult)
			}
			if got[0].Status != c.wantStatus {
				t.Errorf("tool status: %q, want %q", got[0].Status, c.wantStatus)
			}
		})
	}
}

func TestHistoryToTimeline_UserImages(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "look"},
			{Kind: common.BlockImage, Images: []common.ImageRef{{Source: "/x/a.png", Path: "/s/1.png", Width: 10, Height: 10}}},
		}},
	}
	got := historyToTimeline(msgs)
	if len(got) != 1 || got[0].Kind != KindUser {
		t.Fatalf("got %+v", got)
	}
	if len(got[0].Images) != 1 || got[0].Images[0] != "[image: a.png 10x10]" {
		t.Errorf("Images = %q", got[0].Images)
	}
}

func TestQuestionEntry_Resume(t *testing.T) {
	in, result := `{"questions":[{"label":"DB","question":"Which database?"}]}`, "DB: SQLite"
	got := historyToTimeline([]common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolName: "question", ToolUseID: "t1", InputJSON: in}}},
		{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: result}}},
	})
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1", len(got))
	}
	lines := strings.Join(stripAll(renderOne(got[0], 80)), "\n")
	if want := "  ● question Which database?\n    └ DB: SQLite"; lines != want {
		t.Errorf("got  %q\nwant %q", lines, want)
	}
}
