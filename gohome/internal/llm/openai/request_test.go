package openai

import (
	"encoding/json"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func userMsg(text string) common.Message {
	return common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

func assistantMsg(blocks ...common.Block) common.Message {
	return common.Message{Role: common.RoleAssistant, Content: blocks}
}

func TestBuildOpenAIBody(t *testing.T) {
	readFile := common.ToolDef{
		Name:        "read_file",
		Description: "Reads a file from disk.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}
	toolUse := func(id, path string) common.Block {
		return common.Block{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "read_file", InputJSON: `{"path":"` + path + `"}`}
	}
	toolResult := func(id, text string) common.Block {
		return common.Block{Kind: common.BlockToolResult, ToolUseID: id, ResultText: text}
	}
	const (
		tail      = `"stream":true,"stream_options":{"include_usage":true}}`
		toolsJSON = `"tools":[{"type":"function","function":{"name":"read_file","description":"Reads a file from disk.",` +
			`"parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}}],`
	)

	tests := []struct {
		name string
		req  common.Request
		opts bodyOptions
		want string
	}{
		{
			// The assistant message with only tool calls has "content":null.
			name: "whole request",
			req: common.Request{
				Model:  "gpt-4o",
				System: "You are a helpful assistant.",
				Messages: []common.Message{
					userMsg("What files are in /tmp?"),
					assistantMsg(toolUse("call_01", "/tmp")),
					{Role: common.RoleTool, Content: []common.Block{toolResult("call_01", "file1.txt\nfile2.txt")}},
				},
				Tools:     []common.ToolDef{readFile},
				MaxTokens: 1024,
			},
			want: `{"model":"gpt-4o","messages":[{"role":"system","content":"You are a helpful assistant."},` +
				`{"role":"user","content":"What files are in /tmp?"},` +
				`{"role":"assistant","content":null,"tool_calls":[{"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/tmp\"}"}}]},` +
				`{"role":"tool","tool_call_id":"call_01","content":"file1.txt\nfile2.txt"}],` +
				toolsJSON + `"max_tokens":1024,` + tail,
		},
		{
			// The OpenAI wire has no error flag, so an error result says so in
			// its text.
			name: "error tool result starts with Error",
			req: common.Request{
				Model: "m", MaxTokens: 10,
				Messages: []common.Message{
					userMsg("read it"),
					assistantMsg(toolUse("call_01", "/nope")),
					{Role: common.RoleTool, Content: []common.Block{
						{Kind: common.BlockToolResult, ToolUseID: "call_01", ResultText: "read: cannot open", IsError: true},
					}},
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":"read it"},` +
				`{"role":"assistant","content":null,"tool_calls":[{"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/nope\"}"}}]},` +
				`{"role":"tool","tool_call_id":"call_01","content":"Error: read: cannot open"}],"max_tokens":10,` + tail,
		},
		{
			name: "error tool result that already starts with Error is not prefixed again",
			req: common.Request{
				Model: "m", MaxTokens: 10,
				Messages: []common.Message{
					userMsg("read it"),
					assistantMsg(toolUse("call_01", "/nope")),
					{Role: common.RoleTool, Content: []common.Block{
						{Kind: common.BlockToolResult, ToolUseID: "call_01", ResultText: "Error: no such file", IsError: true},
					}},
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":"read it"},` +
				`{"role":"assistant","content":null,"tool_calls":[{"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/nope\"}"}}]},` +
				`{"role":"tool","tool_call_id":"call_01","content":"Error: no such file"}],"max_tokens":10,` + tail,
		},
		{
			name: "no system and no tools are omitted",
			req:  common.Request{Model: "gpt-4o", Messages: []common.Message{userMsg("hi")}, MaxTokens: 100},
			want: `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"max_tokens":100,` + tail,
		},
		{
			// Regression: parallel tool calls give one "tool" message per result.
			name: "multiple tool results become separate messages",
			req: common.Request{
				Model:  "gpt-4o",
				System: "You are a helpful assistant.",
				Messages: []common.Message{
					userMsg("Read both files."),
					assistantMsg(toolUse("call_01", "/tmp/a.txt"), toolUse("call_02", "/tmp/b.txt")),
					{Role: common.RoleTool, Content: []common.Block{toolResult("call_01", "contents of a"), toolResult("call_02", "contents of b")}},
				},
				Tools:     []common.ToolDef{readFile},
				MaxTokens: 1024,
			},
			want: `{"model":"gpt-4o","messages":[{"role":"system","content":"You are a helpful assistant."},` +
				`{"role":"user","content":"Read both files."},` +
				`{"role":"assistant","content":null,"tool_calls":[` +
				`{"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/tmp/a.txt\"}"}},` +
				`{"id":"call_02","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/tmp/b.txt\"}"}}]},` +
				`{"role":"tool","tool_call_id":"call_01","content":"contents of a"},` +
				`{"role":"tool","tool_call_id":"call_02","content":"contents of b"}],` +
				toolsJSON + `"max_tokens":1024,` + tail,
		},
		{
			name: "thinking block dropped",
			req: common.Request{
				Model: "gpt-4o", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("Think about it."),
					assistantMsg(
						common.Block{Kind: common.BlockThinking, Text: "internal reasoning here"},
						common.Block{Kind: common.BlockText, Text: "The answer is 42."},
					),
				},
			},
			want: `{"model":"gpt-4o","messages":[{"role":"user","content":"Think about it."},` +
				`{"role":"assistant","content":"The answer is 42."}],"max_tokens":1024,` + tail,
		},
		{
			name: "redacted thinking dropped",
			req: common.Request{
				Model: "gpt-4o", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("hi"),
					assistantMsg(
						common.Block{Kind: common.BlockRedactedThinking, Data: "opaque=="},
						common.Block{Kind: common.BlockText, Text: "hello"},
					),
				},
			},
			want: `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello"}],"max_tokens":1024,` + tail,
		},
		{
			name: "user blocks joined by newline and thinking-only assistant sends empty content",
			req: common.Request{
				Model: "m", MaxTokens: 10,
				Messages: []common.Message{
					{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "a"}, {Kind: common.BlockText, Text: "b"}}},
					assistantMsg(common.Block{Kind: common.BlockThinking, Text: "hmm"}),
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":"a\nb"},{"role":"assistant","content":""}],"max_tokens":10,` + tail,
		},
		{
			name: "max tokens field empty uses max_tokens",
			req:  common.Request{Model: "gpt-5", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1234},
			opts: bodyOptions{maxTokensField: ""},
			want: `{"model":"gpt-5","messages":[{"role":"user","content":"hi"}],"max_tokens":1234,` + tail,
		},
		{
			name: "max tokens field max_tokens",
			req:  common.Request{Model: "gpt-5", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1234},
			opts: bodyOptions{maxTokensField: config.MaxTokensFieldMaxTokens},
			want: `{"model":"gpt-5","messages":[{"role":"user","content":"hi"}],"max_tokens":1234,` + tail,
		},
		{
			name: "max tokens field max_completion_tokens",
			req:  common.Request{Model: "gpt-5", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1234},
			opts: bodyOptions{maxTokensField: config.MaxTokensFieldMaxCompletionTokens},
			want: `{"model":"gpt-5","messages":[{"role":"user","content":"hi"}],"max_completion_tokens":1234,` + tail,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := buildOpenAIBody(tt.req, tt.opts)
			if err != nil {
				t.Fatalf("buildOpenAIBody error: %v", err)
			}
			if got := string(data); got != tt.want {
				t.Errorf("body mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestBuildOpenAIBody_MaxTokensNotPositive(t *testing.T) {
	for _, n := range []int{0, -1} {
		req := common.Request{Model: "gpt-4o", Messages: []common.Message{userMsg("hi")}, MaxTokens: n}
		if _, err := buildOpenAIBody(req, bodyOptions{}); err == nil {
			t.Errorf("MaxTokens=%d: expected an error", n)
		}
	}
}
