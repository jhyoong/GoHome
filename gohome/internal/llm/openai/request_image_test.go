package openai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func writeImage(t *testing.T) common.ImageRef {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(p, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	return common.ImageRef{Path: p, MediaType: "image/png", Width: 1, Height: 1, Source: "src/a.png"}
}

func messagesJSON(t *testing.T, msgs ...common.Message) string {
	t.Helper()
	b, err := buildOpenAIBody(common.Request{Model: "m", MaxTokens: 10, Messages: msgs}, bodyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	return string(body.Messages)
}

func toolImageMsg(ref common.ImageRef) common.Message {
	return common.Message{Role: common.RoleTool, Content: []common.Block{
		{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "one"},
		{Kind: common.BlockToolResult, ToolUseID: "t2", ResultText: "Image: a.png", Images: []common.ImageRef{ref}},
	}}
}

const imgPart = `{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}`
const toolImgText = `{"type":"text","text":"Image from tool result t2: src/a.png"}`

func TestOpenAI_UserImage(t *testing.T) {
	ref := writeImage(t)
	got := messagesJSON(t,
		common.Message{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "look"},
			{Kind: common.BlockImage, Image: &ref},
		}},
		userMsg("plain"))
	want := `[{"role":"user","content":[{"type":"text","text":"look"},` + imgPart + `]},{"role":"user","content":"plain"}]`
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestOpenAI_ToolImageAddsUserMessage(t *testing.T) {
	ref := writeImage(t)
	got := messagesJSON(t, toolImageMsg(ref))
	want := `[{"role":"tool","tool_call_id":"t1","content":"one"},` +
		`{"role":"tool","tool_call_id":"t2","content":"Image: a.png"},` +
		`{"role":"user","content":[` + toolImgText + `,` + imgPart + `]}]`
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestOpenAI_ToolImageMergesWithNextUser(t *testing.T) {
	ref := writeImage(t)
	got := messagesJSON(t, toolImageMsg(ref), userMsg("next"))
	want := `[{"role":"tool","tool_call_id":"t1","content":"one"},` +
		`{"role":"tool","tool_call_id":"t2","content":"Image: a.png"},` +
		`{"role":"user","content":[` + toolImgText + `,` + imgPart + `,{"type":"text","text":"next"}]}]`
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestTranslateOpenAI_MissingImage(t *testing.T) {
	ref := common.ImageRef{Path: "/nope/x.png", MediaType: "image/png"}
	out, err := translateUserMessage(common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockImage, Image: &ref}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `[{"role":"user","content":[{"type":"text","text":"[image missing: /nope/x.png]"}]}]`; string(b) != want {
		t.Fatalf("got %s want %s", b, want)
	}
}
