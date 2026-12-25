package anthropic

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestAnthropic_BlankTextNotSent(t *testing.T) {
	ref := writeImage(t)
	text := func(s string) common.Block { return common.Block{Kind: common.BlockText, Text: s} }
	thinking := common.Block{Kind: common.BlockThinking, Text: " ", Signature: "sig"}
	toolUse := common.Block{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "a", InputJSON: `{}`}
	const (
		thinkingJSON = `{"type":"thinking","thinking":" ","signature":"sig"}`
		toolUseJSON  = `{"type":"tool_use","id":"t1","name":"a","input":{}}`
		mark         = `,"cache_control":{"type":"ephemeral"}}`
	)
	user := func(blocks ...common.Block) common.Message {
		return common.Message{Role: common.RoleUser, Content: blocks}
	}
	result := func(s string, images ...common.ImageRef) common.Message {
		return toolMsg(common.Block{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: s, Images: images})
	}
	for _, c := range []struct {
		name string
		msg  common.Message
		want string
	}{
		{"blank reply", assistantMsg(text(" \n")), `[{"type":"text","text":"[Empty reply]"` + mark + `]`},
		{"reply with no blocks", assistantMsg(), `[{"type":"text","text":"[Empty reply]"` + mark + `]`},
		{"thinking only", assistantMsg(thinking), `[` + thinkingJSON + `,{"type":"text","text":"[Empty reply]"` + mark + `]`},
		{"blank text between thinking and a call", assistantMsg(thinking, text("\n\n"), toolUse),
			`[` + thinkingJSON + `,` + strings.TrimSuffix(toolUseJSON, "}") + mark + `]`},
		{"blank text last", assistantMsg(text("hi"), text(" ")), `[{"type":"text","text":"hi"` + mark + `]`},
		{"blank text with an image", user(text("look"), text(" "), common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}}),
			`[{"type":"text","text":"look"` + mark + `,` + imgJSON + `]`},
		{"blank user message", user(text(" ")), `[{"type":"text","text":"[Empty message]"` + mark + `]`},
		{"white space around text stays", user(text(" a\n")), `[{"type":"text","text":" a\n"` + mark + `]`},
		{"empty tool result", result(""), `[{"type":"tool_result","tool_use_id":"t1","content":""` + mark + `]`},
		{"blank tool result", result(" "), `[{"type":"tool_result","tool_use_id":"t1","content":" "` + mark + `]`},
		{"blank tool result with an image", result(" ", ref),
			`[{"type":"tool_result","tool_use_id":"t1","content":[` + imgJSON + `]` + mark + `]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := buildJSON(t, true, c.msg); !strings.Contains(got, `"content":`+c.want+`}]`) {
				t.Errorf("got %s\nwant content %s", got, c.want)
			}
		})
	}
}

func TestAnthropic_BlankSystemNotSent(t *testing.T) {
	b, err := buildAnthropicBody(common.Request{Model: "m", System: " \n", MaxTokens: 10, Messages: []common.Message{userMsg("hi")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"system"`) {
		t.Errorf("got %s, want no system", b)
	}
}
