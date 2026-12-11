package anthropic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func writeImage(t *testing.T) common.ImageRef {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(p, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	return common.ImageRef{Path: p, MediaType: "image/png", Width: 1, Height: 1}
}

func buildJSON(t *testing.T, cache bool, msgs ...common.Message) string {
	t.Helper()
	b, err := buildAnthropicBody(common.Request{Model: "m", MaxTokens: 10, Messages: msgs}, cache)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const imgJSON = `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}}`

func TestAnthropic_UserImage(t *testing.T) {
	ref := writeImage(t)
	got := buildJSON(t, false, common.Message{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: "look"},
		{Kind: common.BlockImage, Images: []common.ImageRef{ref}},
	}})
	want := `"content":[{"type":"text","text":"look"},` + imgJSON + `]`
	if !strings.Contains(got, want) {
		t.Fatalf("got %s\nwant substring %s", got, want)
	}
}

func TestAnthropic_ToolResultImage(t *testing.T) {
	ref := writeImage(t)
	got := buildJSON(t, false,
		toolMsg(common.Block{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "Image: a.png (1x1)", Images: []common.ImageRef{ref}}),
		toolMsg(common.Block{Kind: common.BlockToolResult, ToolUseID: "t2", ResultText: "plain"}),
	)
	want := `{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"Image: a.png (1x1)"},` + imgJSON + `]}`
	if !strings.Contains(got, want) {
		t.Fatalf("got %s\nwant substring %s", got, want)
	}
	if !strings.Contains(got, `"tool_use_id":"t2","content":"plain"`) {
		t.Fatalf("text-only tool result must keep string content: %s", got)
	}
}

func TestTranslateAnthropic_MissingImage(t *testing.T) {
	ref := common.ImageRef{Path: "/nope/x.png", MediaType: "image/png"}
	am, err := translateUserMessage(common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockImage, Images: []common.ImageRef{ref}}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(am.Content)
	if want := `[{"type":"text","text":"[image missing: /nope/x.png]"}]`; string(b) != want {
		t.Fatalf("got %s want %s", b, want)
	}
}

func TestAnthropic_PromptCacheWithToolImage(t *testing.T) {
	ref := writeImage(t)
	got := buildJSON(t, true,
		toolMsg(common.Block{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "r", Images: []common.ImageRef{ref}}))
	want := `"tool_use_id":"t1","content":[{"type":"text","text":"r"},` + imgJSON + `],"cache_control":{"type":"ephemeral"}`
	if !strings.Contains(got, want) {
		t.Fatalf("got %s\nwant substring %s", got, want)
	}
}
