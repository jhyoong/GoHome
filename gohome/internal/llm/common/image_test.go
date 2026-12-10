package common

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageRefLabel(t *testing.T) {
	r := ImageRef{Source: "/a/shot.png", Width: 1200, Height: 800}
	if got, want := r.Label(), "[image: shot.png 1200x800]"; got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
	r.OrigWidth, r.OrigHeight = 3024, 1964
	want := "[image: shot.png 1200x800] (resized from 3024x1964)"
	if got := r.Label(); got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
}

func TestImageRefTokens(t *testing.T) {
	if got := (ImageRef{Width: 1500, Height: 750}).Tokens(); got != 1500 {
		t.Errorf("Tokens() = %d, want 1500", got)
	}
}

func TestImageRefData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(p, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := (ImageRef{Path: p}).Data()
	if err != nil || !bytes.Equal(got, []byte{1, 2, 3}) {
		t.Errorf("Data() = %v, %v; want [1 2 3]", got, err)
	}
	if _, err := (ImageRef{Path: filepath.Join(t.TempDir(), "missing.png")}).Data(); err == nil {
		t.Error("Data() on a missing path returned no error")
	}
}

func TestBlockImageJSON(t *testing.T) {
	b := Block{Kind: BlockImage, Images: []ImageRef{{Path: "/x/a.png", MediaType: "image/png", Width: 1, Height: 1}}}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, `"path"`) || strings.Contains(s, `"data"`) {
		t.Errorf("unexpected JSON: %s", s)
	}
}

func TestWithoutImages(t *testing.T) {
	img := ImageRef{Path: "/copies/abc.png", Source: "shot.png", Width: 2, Height: 2}
	noSrc := ImageRef{Path: "/copies/def.png", Width: 2, Height: 2}
	msgs := []Message{
		{Role: RoleUser, Content: []Block{
			{Kind: BlockText, Text: "look"},
			{Kind: BlockImage, Images: []ImageRef{img}},
			{Kind: BlockImage, Images: []ImageRef{noSrc}},
		}},
		{Role: RoleAssistant, Content: []Block{{Kind: BlockToolUse, ToolUseID: "t1", ToolName: "read"}}},
		{Role: RoleTool, Content: []Block{
			{Kind: BlockToolResult, ToolUseID: "t1", ResultText: "Image: shot.png (2x2)", Images: []ImageRef{img}},
			{Kind: BlockToolResult, ToolUseID: "t2", ResultText: "plain"},
		}},
	}
	before, _ := json.Marshal(msgs)

	got := WithoutImages(msgs)

	if HasImages(got) {
		t.Fatalf("WithoutImages left images: %+v", got)
	}
	user := got[0].Content
	if len(user) != 3 || user[1].Kind != BlockText || user[1].Text != "[image not sent: shot.png]" ||
		user[2].Kind != BlockText || user[2].Text != "[image not sent: /copies/def.png]" {
		t.Errorf("user blocks = %+v", user)
	}
	res := got[2].Content[0]
	if res.ResultText != "Image: shot.png (2x2)\n[image not sent: shot.png]" || res.Images != nil {
		t.Errorf("tool result = %+v", res)
	}
	if got[2].Content[1].ResultText != "plain" {
		t.Errorf("plain tool result changed: %+v", got[2].Content[1])
	}
	after, _ := json.Marshal(msgs)
	if string(before) != string(after) {
		t.Errorf("WithoutImages changed its input:\nbefore %s\nafter  %s", before, after)
	}
	if !HasImages(msgs) {
		t.Error("HasImages(msgs) = false, want true")
	}
}

func TestImageRefMissingText(t *testing.T) {
	r := ImageRef{Path: "/copies/abc.png", Source: "shot.png"}
	if got, want := r.MissingText(), "[image missing: /copies/abc.png]"; got != want {
		t.Errorf("MissingText() = %q, want %q", got, want)
	}
}
