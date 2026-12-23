package session

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

var tsField = regexp.MustCompile(`"ts":"([^"]*)"`)

// encodeFixedTS encodes ev and replaces the timestamp with "TS", after
// checking that it is RFC3339. That leaves the whole line to compare.
func encodeFixedTS(t *testing.T, ev any) string {
	t.Helper()
	b, err := EncodeEvent(ev)
	if err != nil {
		t.Fatalf("EncodeEvent(%T): %v", ev, err)
	}
	m := tsField.FindSubmatch(b)
	if m == nil {
		t.Fatalf("no ts field in %s", b)
	}
	if _, err := time.Parse(time.RFC3339, string(m[1])); err != nil {
		t.Errorf("ts %q is not RFC3339: %v", m[1], err)
	}
	return tsField.ReplaceAllString(string(b), `"ts":"TS"`)
}

func TestEncodeEvent(t *testing.T) {
	text := []common.Block{{Kind: common.BlockText, Text: "hello"}}
	cases := []struct {
		name string
		ev   any
		want string
	}{
		{"session_start",
			SessionStart{ID: "s1", ParentID: "p1", CWD: "/home", Model: "gpt-4o", ModelConfig: "https://x", Depth: 2},
			`{"type":"session_start","ts":"TS","id":"s1","parentId":"p1","cwd":"/home","model":"gpt-4o","modelConfig":"https://x","depth":2,"startedAt":"0001-01-01T00:00:00Z"}`},
		{"model_change", ModelChange{Model: "m", ModelConfig: "c"},
			`{"type":"model_change","ts":"TS","model":"m","modelConfig":"c"}`},
		{"user_message", UserMessage{Content: text},
			`{"type":"user_message","ts":"TS","content":[{"kind":"text","text":"hello"}]}`},
		{"assistant_message",
			AssistantMessage{Content: text, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 10, OutputTokens: 5}},
			`{"type":"assistant_message","ts":"TS","content":[{"kind":"text","text":"hello"}],"stopReason":"end_turn","usage":{"inputTokens":10,"outputTokens":5}}`},
		{"tool_result", ToolResult{ToolUseID: "tu1", Content: "output"},
			`{"type":"tool_result","ts":"TS","toolUseId":"tu1","content":"output","isError":false}`},
		{"approval", Approval{ToolUseID: "tu2", Outcome: "allow"},
			`{"type":"approval","ts":"TS","toolUseId":"tu2","outcome":"allow"}`},
		{"subagent_resumed", SubagentResumed{ParentToolUseID: "tu3"},
			`{"type":"subagent_resumed","ts":"TS","parentToolUseId":"tu3"}`},
		{"subagent_spawn", SubagentSpawn{ChildID: "child1", Task: "do something"},
			`{"type":"subagent_spawn","ts":"TS","childId":"child1","task":"do something"}`},
		{"subagent_done", SubagentDone{ChildID: "child1", IsError: true},
			`{"type":"subagent_done","ts":"TS","childId":"child1","isError":true}`},
		{"session_end", SessionEnd{Reason: "done"},
			`{"type":"session_end","ts":"TS","reason":"done"}`},
		{"compaction", Compaction{BeforeTokens: 95000, AfterTokens: 40000, Summary: "The user was working on..."},
			`{"type":"compaction","ts":"TS","beforeTokens":95000,"afterTokens":40000,"summary":"The user was working on..."}`},
		{"warning", Warning{Message: "bad input"},
			`{"type":"warning","ts":"TS","message":"bad input"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := encodeFixedTS(t, c.ev); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestApprovalEvent_NoPasswordField(t *testing.T) {
	data, err := EncodeEvent(Approval{ToolUseID: "tu1", Outcome: "user_once"})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if strings.Contains(strings.ToLower(string(data)), "password") {
		t.Errorf("approval event JSON must not contain password field: %s", data)
	}
}

func TestEncodeUnknownType(t *testing.T) {
	_, err := EncodeEvent(struct{ X string }{X: "??"})
	if err == nil {
		t.Error("expected error for unknown type, got nil")
	}
}

// TestEncodeEvent_UserImageHasNoBytes checks that a saved user message with
// an image holds the copy's path, never the image bytes.
func TestEncodeEvent_UserImageHasNoBytes(t *testing.T) {
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.png", MediaType: "image/png", Width: 10, Height: 10, Source: "a.png"}
	data, err := EncodeEvent(UserMessage{Content: []common.Block{
		{Kind: common.BlockText, Text: "see a.png"},
		{Kind: common.BlockImage, Images: []common.ImageRef{ref}},
	}})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	s := string(data)
	for _, key := range []string{`"base64"`, `"data"`} {
		if strings.Contains(s, key) {
			t.Errorf("user message has %s key: %s", key, s)
		}
	}
	if !strings.Contains(s, `"path":"/s/x-images/0123456789abcdef.png"`) {
		t.Errorf("user message has no image path: %s", s)
	}
}

func TestEncodeEvent_Parked(t *testing.T) {
	data, err := EncodeEvent(Parked{ToolUseID: "t2"})
	if err != nil {
		t.Fatalf("EncodeEvent: %v", err)
	}
	got := string(data)
	if !strings.HasPrefix(got, `{"type":"parked"`) {
		t.Errorf("line = %s, want it to start with {\"type\":\"parked\"", got)
	}
	if !strings.Contains(got, `"toolUseId":"t2"`) {
		t.Errorf("line = %s, want toolUseId t2", got)
	}
	if strings.Contains(got, "childId") {
		t.Errorf("line = %s, want no childId when empty", got)
	}
}
