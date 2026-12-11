package openai

import (
	"encoding/base64"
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
			{Kind: common.BlockImage, Images: []common.ImageRef{ref}},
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

// A copy larger than the encoder's chunk, with a length that needs padding.
func TestImagePart_LargePadded(t *testing.T) {
	data := make([]byte, 5000)
	for i := range data {
		data[i] = byte(i)
	}
	p := filepath.Join(t.TempDir(), "big.png")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	part, ok := imagePart(common.ImageRef{Path: p, MediaType: "image/png"}).(openaiImagePart)
	if !ok {
		t.Fatal("imagePart did not return an image part")
	}
	if want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data); part.ImageURL.URL != want {
		t.Fatalf("url differs: got %d bytes, want %d", len(part.ImageURL.URL), len(want))
	}
}

func TestTranslateOpenAI_MissingImage(t *testing.T) {
	ref := common.ImageRef{Path: "/nope/x.png", MediaType: "image/png"}
	out, err := translateUserMessage(common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockImage, Images: []common.ImageRef{ref}}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `[{"role":"user","content":[{"type":"text","text":"[image missing: /nope/x.png]"}]}]`; string(b) != want {
		t.Fatalf("got %s want %s", b, want)
	}
}

func TestOpenAI_EmptyTextNotSent(t *testing.T) {
	ref := writeImage(t)
	imageOnly := common.Message{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: ""},
		{Kind: common.BlockImage, Images: []common.ImageRef{ref}},
	}}
	got := messagesJSON(t, imageOnly)
	if want := `[{"role":"user","content":[` + imgPart + `]}]`; got != want {
		t.Errorf("image with empty text:\ngot  %s\nwant %s", got, want)
	}

	// Merged after the tool result images: no empty text part either.
	got = messagesJSON(t, toolImageMsg(ref), imageOnly)
	want := `[{"role":"tool","tool_call_id":"t1","content":"one"},` +
		`{"role":"tool","tool_call_id":"t2","content":"Image: a.png"},` +
		`{"role":"user","content":[` + toolImgText + `,` + imgPart + `,` + imgPart + `]}]`
	if got != want {
		t.Errorf("merged image with empty text:\ngot  %s\nwant %s", got, want)
	}
	got = messagesJSON(t, toolImageMsg(ref), userMsg(""))
	want = `[{"role":"tool","tool_call_id":"t1","content":"one"},` +
		`{"role":"tool","tool_call_id":"t2","content":"Image: a.png"},` +
		`{"role":"user","content":[` + toolImgText + `,` + imgPart + `]}]`
	if got != want {
		t.Errorf("merged empty text:\ngot  %s\nwant %s", got, want)
	}
}
