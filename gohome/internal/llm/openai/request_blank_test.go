package openai

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestOpenAI_BlankTextNotSent(t *testing.T) {
	ref := writeImage(t)
	text := func(s string) common.Block { return common.Block{Kind: common.BlockText, Text: s} }
	thinking := common.Block{Kind: common.BlockThinking, Text: "hmm"}
	toolUse := common.Block{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "a", InputJSON: `{}`}
	user := func(blocks ...common.Block) common.Message {
		return common.Message{Role: common.RoleUser, Content: blocks}
	}
	const (
		empty = `[{"role":"assistant","content":"[Empty reply]"}]`
		call  = `[{"role":"assistant","content":null,"tool_calls":[{"id":"t1","type":"function","function":{"name":"a","arguments":"{}"}}]}]`
	)
	for _, c := range []struct {
		name string
		msg  common.Message
		want string
	}{
		{"blank reply", assistantMsg(text(" \n")), empty},
		{"thinking only", assistantMsg(thinking), empty},
		{"reply with no blocks", assistantMsg(), empty},
		{"blank text before a call", assistantMsg(thinking, text("\n\n"), toolUse), call},
		{"white space between texts stays", assistantMsg(text("a"), text(" "), text("b")), `[{"role":"assistant","content":"a b"}]`},
		{"blank user message", user(text(" ")), `[{"role":"user","content":"[Empty message]"}]`},
		{"blank user text dropped", user(text("a"), text(" "), text("b")), `[{"role":"user","content":"a\nb"}]`},
		{"blank text with an image", user(text(" "), common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}}),
			`[{"role":"user","content":[` + imgPart + `]}]`},
		{"empty tool result", common.Message{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "t1"}}},
			`[{"role":"tool","tool_call_id":"t1","content":""}]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := messagesJSON(t, c.msg); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}

	got := messagesJSON(t, toolImageMsg(ref), userMsg(" "))
	if strings.Contains(got, `"text":" "`) || strings.Contains(got, common.EmptyMessageText) {
		t.Errorf("blank message merged into the image message: %s", got)
	}
}

func TestOpenAI_BlankSystemNotSent(t *testing.T) {
	b, err := buildOpenAIBody(common.Request{Model: "m", System: " \n", MaxTokens: 10, Messages: []common.Message{userMsg("hi")}}, bodyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"system"`) {
		t.Errorf("got %s, want no system message", b)
	}
}
