package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

func skillSet(t *testing.T) *skills.Set {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nDo x.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return skills.Scan(root, "", nil)
}

func TestSkillTool_Loads(t *testing.T) {
	set := skillSet(t)
	want, err := set.Load("x")
	if err != nil {
		t.Fatal(err)
	}
	res, err := SkillTool{Set: set}.Execute(context.Background(), json.RawMessage(`{"name":"x"}`))
	if err != nil || res.IsError || res.Content != want {
		t.Errorf("Execute = %+v, %v; want content %q", res, err, want)
	}
}

func TestSkillTool_Unknown(t *testing.T) {
	res, err := SkillTool{Set: skillSet(t)}.Execute(context.Background(), json.RawMessage(`{"name":"nope"}`))
	if err != nil || !res.IsError || !strings.Contains(res.Content, "unknown skill") {
		t.Errorf("Execute = %+v, %v", res, err)
	}
}

func TestSkillTool_BadInput(t *testing.T) {
	for _, in := range []string{`{}`, `{"name":""}`, `not json`, `{"name":5}`} {
		res, err := SkillTool{Set: skillSet(t)}.Execute(context.Background(), json.RawMessage(in))
		if err != nil || !res.IsError {
			t.Errorf("Execute(%s) = %+v, %v; want an error result", in, res, err)
		}
	}
}

func TestSkillTool_Schema(t *testing.T) {
	tool := SkillTool{}
	if tool.Name() != "skill" {
		t.Errorf("Name() = %q", tool.Name())
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil || len(schema.Required) != 1 || schema.Required[0] != "name" {
		t.Errorf("schema %s: %v", tool.InputSchema(), err)
	}
}

func TestSkillTool_TextAlreadyShown(t *testing.T) {
	set := skillSet(t)
	full, err := set.Load("x")
	if err != nil {
		t.Fatal(err)
	}
	for _, shown := range []bool{true, false} {
		ctx := WithSkillTextShown(context.Background(), func(text string) bool { return shown && text == full })
		res, err := SkillTool{Set: set}.Execute(ctx, json.RawMessage(`{"name":"x"}`))
		want := full
		if shown {
			want = SkillAlreadyLoaded("x")
		}
		if err != nil || res.IsError || res.Content != want {
			t.Errorf("shown = %v: Execute = %+v, %v; want %q", shown, res, err, want)
		}
	}
}
