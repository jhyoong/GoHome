// Package common holds shared client code.
package common

import (
	"context"
	"encoding/json"
	"fmt"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type BlockKind string

const (
	BlockText             BlockKind = "text"
	BlockToolUse          BlockKind = "tool_use"
	BlockToolResult       BlockKind = "tool_result"
	BlockThinking         BlockKind = "thinking"
	BlockImage            BlockKind = "image"
	BlockRedactedThinking BlockKind = "redacted_thinking"
)

type Block struct {
	Kind         BlockKind  `json:"kind"`
	Text         string     `json:"text,omitempty"`
	Signature    string     `json:"signature,omitempty"`
	Data         string     `json:"data,omitempty"`
	ToolUseID    string     `json:"toolUseId,omitempty"`
	ToolName     string     `json:"toolName,omitempty"`
	InputJSON    string     `json:"inputJson,omitempty"`
	ResultText   string     `json:"resultText,omitempty"`
	IsError      bool       `json:"isError,omitempty"`
	Images       []ImageRef `json:"images,omitempty"`
	InvalidInput bool       `json:"invalidInput,omitempty"`
}

type Message struct {
	Role       Role    `json:"role"`
	Content    []Block `json:"content"`
	StopReason string  `json:"stopReason,omitempty"`
}

func StopNotice(stopReason string) string {
	switch stopReason {
	case "", "end_turn", "stop", "stop_sequence", "tool_use", "tool_calls":
		return ""
	case "max_tokens", "length":
		return "Response cut off: the model reached its output token limit (" + stopReason + ")."
	case "model_context_window_exceeded":
		return "Response cut off: the context window of the model is full (" + stopReason + ")."
	case "refusal":
		return "The model refused to answer, or to finish this reply (" + stopReason + ")."
	case "content_filter":
		return "Response cut off: a content filter of the server stopped the reply (" + stopReason + ")."
	}
	return fmt.Sprintf("The model stopped for a reason that gohome does not know: %q. The reply may be incomplete.", stopReason)
}

type EventKind string

const (
	EventTextDelta        EventKind = "text_delta"
	EventToolCallDone     EventKind = "tool_call_done"
	EventTurnDone         EventKind = "turn_done"
	EventError            EventKind = "error"
	EventThinkingDelta    EventKind = "thinking_delta"
	EventThinkingDone     EventKind = "thinking_done"
	EventRedactedThinking EventKind = "redacted_thinking"
)

type Usage struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	CacheReadTokens  int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitempty"`
}

func (u Usage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

type StreamEvent struct {
	Kind          EventKind
	TextDelta     string
	ThinkingDelta string
	Signature     string
	Data          string
	ToolCallID    string
	ToolName      string
	InputJSON     string
	StopReason    string
	Usage         *Usage
	Err           error
}

type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type ThinkingMode string

const (
	ThinkingModeOff      ThinkingMode = "off"
	ThinkingModeAdaptive ThinkingMode = "adaptive"
	ThinkingModeBudget   ThinkingMode = "budget"
)

type Request struct {
	Model           string
	System          string
	Messages        []Message
	Tools           []ToolDef
	MaxTokens       int
	Thinking        ThinkingMode
	ThinkingBudget  int
	ReasoningEffort string
	MaxRetries      *int
	OnRetry         func(RetryInfo)
}

type Client interface {
	Stream(ctx context.Context, req Request) (<-chan StreamEvent, error)
}
