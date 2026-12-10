package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func userMsg(text string) common.Message {
	return common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

func assistantMsg(blocks ...common.Block) common.Message {
	return common.Message{Role: common.RoleAssistant, Content: blocks}
}

func toolMsg(blocks ...common.Block) common.Message {
	return common.Message{Role: common.RoleTool, Content: blocks}
}

func TestBuildAnthropicBody(t *testing.T) {
	readFile := common.ToolDef{
		Name:        "read_file",
		Description: "Reads a file from disk.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}
	toolUse := func(id, name, input string) common.Block {
		return common.Block{Kind: common.BlockToolUse, ToolUseID: id, ToolName: name, InputJSON: input}
	}
	toolResult := func(id, text string) common.Block {
		return common.Block{Kind: common.BlockToolResult, ToolUseID: id, ResultText: text}
	}

	tests := []struct {
		name        string
		req         common.Request
		promptCache bool
		want        string
	}{
		{
			name: "whole request",
			req: common.Request{
				Model:  "claude-3-5-haiku-20241022",
				System: "You are a helpful assistant.",
				Messages: []common.Message{
					userMsg("What files are in /tmp?"),
					assistantMsg(toolUse("toolu_01", "read_file", `{"path":"/tmp"}`)),
					toolMsg(toolResult("toolu_01", "file1.txt\nfile2.txt")),
				},
				Tools:     []common.ToolDef{readFile},
				MaxTokens: 1024,
			},
			want: `{"model":"claude-3-5-haiku-20241022","system":"You are a helpful assistant.",` +
				`"messages":[{"role":"user","content":[{"type":"text","text":"What files are in /tmp?"}]},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"read_file","input":{"path":"/tmp"}}]},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"file1.txt\nfile2.txt"}]}],` +
				`"tools":[{"name":"read_file","description":"Reads a file from disk.","input_schema":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}],` +
				`"max_tokens":1024,"stream":true}`,
		},
		{
			name: "no system and no tools are omitted",
			req:  common.Request{Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 100},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":100,"stream":true}`,
		},
		{
			name: "budget thinking",
			req: common.Request{
				Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 16384,
				Thinking: common.ThinkingModeBudget, ThinkingBudget: 10240,
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":16384,"stream":true,` +
				`"thinking":{"type":"enabled","budget_tokens":10240}}`,
		},
		{
			name: "thinking off omits thinking",
			req: common.Request{
				Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 4096,
				Thinking: common.ThinkingModeOff, ThinkingBudget: 2048,
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":4096,"stream":true}`,
		},
		{
			name: "adaptive thinking has no budget",
			req: common.Request{
				Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 16384,
				Thinking: common.ThinkingModeAdaptive, ThinkingBudget: 10240,
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":16384,"stream":true,` +
				`"thinking":{"type":"adaptive","display":"summarized"}}`,
		},
		{
			name: "reasoning effort is sent unchanged",
			req: common.Request{
				Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 4096,
				Thinking: common.ThinkingModeAdaptive, ReasoningEffort: "xhigh",
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":4096,"stream":true,` +
				`"thinking":{"type":"adaptive","display":"summarized"},"output_config":{"effort":"xhigh"}}`,
		},
		{
			name: "no reasoning effort omits output_config",
			req: common.Request{
				Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 4096,
				Thinking: common.ThinkingModeAdaptive,
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":4096,"stream":true,` +
				`"thinking":{"type":"adaptive","display":"summarized"}}`,
		},
		{
			// Session resume: the thinking block and its signature go back before the text.
			name: "thinking block kept in order",
			req: common.Request{
				Model: "m", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("Think about it."),
					assistantMsg(
						common.Block{Kind: common.BlockThinking, Text: "internal reasoning here", Signature: "sig-abc123"},
						common.Block{Kind: common.BlockText, Text: "The answer is 42."},
					),
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"Think about it."}]},` +
				`{"role":"assistant","content":[{"type":"thinking","thinking":"internal reasoning here","signature":"sig-abc123"},` +
				`{"type":"text","text":"The answer is 42."}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name: "redacted thinking and empty thinking",
			req: common.Request{
				Model: "m", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("hi"),
					assistantMsg(
						common.Block{Kind: common.BlockRedactedThinking, Data: "opaque=="},
						common.Block{Kind: common.BlockThinking, Signature: "sig-1"},
						common.Block{Kind: common.BlockText, Text: "hello"},
					),
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},` +
				`{"role":"assistant","content":[{"type":"redacted_thinking","data":"opaque=="},` +
				`{"type":"thinking","thinking":"","signature":"sig-1"},{"type":"text","text":"hello"}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name: "empty tool input becomes {} and error result is flagged",
			req: common.Request{
				Model: "m", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("clean up"),
					assistantMsg(toolUse("toolu_01", "shell", "")),
					toolMsg(common.Block{Kind: common.BlockToolResult, ToolUseID: "toolu_01", ResultText: "error", IsError: true}),
				},
			},
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"clean up"}]},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"shell","input":{}}]},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"error","is_error":true}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name: "prompt cache off keeps system a string",
			req:  common.Request{Model: "m", System: "sys prompt", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1024},
			want: `{"model":"m","system":"sys prompt","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name:        "prompt cache marks system and last block",
			req:         common.Request{Model: "m", System: "sys prompt", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1024},
			promptCache: true,
			want: `{"model":"m","system":[{"type":"text","text":"sys prompt","cache_control":{"type":"ephemeral"}}],` +
				`"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name:        "prompt cache with empty system marks only the last block",
			req:         common.Request{Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: 1024},
			promptCache: true,
			want:        `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name: "prompt cache marks only the last tool result",
			req: common.Request{
				Model: "m", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("list"),
					assistantMsg(toolUse("t1", "a", `{}`), toolUse("t2", "b", `{}`)),
					toolMsg(toolResult("t1", "r1"), toolResult("t2", "r2")),
				},
			},
			promptCache: true,
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"list"}]},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"a","input":{}},{"type":"tool_use","id":"t2","name":"b","input":{}}]},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"r1"},` +
				`{"type":"tool_result","tool_use_id":"t2","content":"r2","cache_control":{"type":"ephemeral"}}]}],"max_tokens":1024,"stream":true}`,
		},
		{
			name: "prompt cache skips thinking blocks",
			req: common.Request{
				Model: "m", MaxTokens: 1024,
				Messages: []common.Message{
					userMsg("hi"),
					assistantMsg(
						common.Block{Kind: common.BlockText, Text: "answer"},
						common.Block{Kind: common.BlockThinking, Text: "hmm", Signature: "sig"},
						common.Block{Kind: common.BlockRedactedThinking, Data: "xyz"},
					),
				},
			},
			promptCache: true,
			want: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},` +
				`{"role":"assistant","content":[{"type":"text","text":"answer","cache_control":{"type":"ephemeral"}},` +
				`{"type":"thinking","thinking":"hmm","signature":"sig"},{"type":"redacted_thinking","data":"xyz"}]}],"max_tokens":1024,"stream":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := buildAnthropicBody(tt.req, tt.promptCache)
			if err != nil {
				t.Fatalf("buildAnthropicBody error: %v", err)
			}
			if got := string(data); got != tt.want {
				t.Errorf("body mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestBuildAnthropicBody_MaxTokensNotPositive(t *testing.T) {
	for _, n := range []int{0, -1} {
		req := common.Request{Model: "m", Messages: []common.Message{userMsg("hi")}, MaxTokens: n}
		if _, err := buildAnthropicBody(req, false); err == nil {
			t.Errorf("MaxTokens=%d: expected an error", n)
		}
	}
}
