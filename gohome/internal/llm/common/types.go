package common

import (
	"context"
	"encoding/json"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type BlockKind string

const (
	BlockText       BlockKind = "text"
	BlockToolUse    BlockKind = "tool_use"
	BlockToolResult BlockKind = "tool_result"
	BlockThinking   BlockKind = "thinking"
	BlockImage      BlockKind = "image"
	// BlockRedactedThinking holds encrypted thinking in Data. It is sent back
	// to the Anthropic API unchanged and never shown or sent to OpenAI.
	BlockRedactedThinking BlockKind = "redacted_thinking"
)

type Block struct {
	Kind       BlockKind `json:"kind"`
	Text       string    `json:"text,omitempty"`
	Signature  string    `json:"signature,omitempty"`
	Data       string    `json:"data,omitempty"` // redacted_thinking payload
	ToolUseID  string    `json:"toolUseId,omitempty"`
	ToolName   string    `json:"toolName,omitempty"`
	InputJSON  string    `json:"inputJson,omitempty"`
	ResultText string    `json:"resultText,omitempty"`
	IsError    bool      `json:"isError,omitempty"`
	// Images holds the image of a BlockImage, or the images of a
	// BlockToolResult.
	Images []ImageRef `json:"images,omitempty"`
	// InvalidInput marks a tool_use whose streamed input was not valid JSON
	// (InputJSON then holds "{}"). It is saved to the session file, so a
	// resumed parked run does not run the call. It is never sent to the model.
	InvalidInput bool `json:"invalidInput,omitempty"`
}

type Message struct {
	Role    Role    `json:"role"`
	Content []Block `json:"content"`
	// StopReason is why an assistant message ended. It is kept for display
	// only and is not sent to the model.
	StopReason string `json:"stopReason,omitempty"`
}

// TokenLimitNotice returns the notice shown when a response was cut off by the
// output token limit, or "" for any other stop reason.
func TokenLimitNotice(stopReason string) string {
	if stopReason == "max_tokens" || stopReason == "length" {
		return "Response cut off: the model reached its output token limit (" + stopReason + ")."
	}
	return ""
}

type EventKind string

const (
	EventTextDelta     EventKind = "text_delta"
	EventToolCallDone  EventKind = "tool_call_done"
	EventTurnDone      EventKind = "turn_done"
	EventError         EventKind = "error"
	EventThinkingDelta EventKind = "thinking_delta"
	EventThinkingDone  EventKind = "thinking_done"
	// EventRedactedThinking carries one whole redacted_thinking block in Data.
	EventRedactedThinking EventKind = "redacted_thinking"
)

type Usage struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	CacheReadTokens  int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitempty"`
}

// Total returns the tokens one request occupied: input, output and cache
// reads and writes.
func (u Usage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

type StreamEvent struct {
	Kind          EventKind
	TextDelta     string
	ThinkingDelta string
	Signature     string
	Data          string // redacted_thinking payload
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

// ThinkingMode selects how a request asks the model to think.
type ThinkingMode string

const (
	// ThinkingModeOff sends no thinking parameter. The empty mode means off.
	ThinkingModeOff ThinkingMode = "off"
	// ThinkingModeAdaptive lets the model decide how much to think.
	ThinkingModeAdaptive ThinkingMode = "adaptive"
	// ThinkingModeBudget enables thinking with a fixed token budget.
	ThinkingModeBudget ThinkingMode = "budget"
)

type Request struct {
	Model          string
	System         string
	Messages       []Message
	Tools          []ToolDef
	MaxTokens      int
	Thinking       ThinkingMode
	ThinkingBudget int // token budget, used only in ThinkingModeBudget
	// ReasoningEffort is passed through unchanged: reasoning_effort on the
	// OpenAI wire, output_config.effort on the Anthropic wire.
	ReasoningEffort string
	// MaxRetries, when not nil, replaces the retry limit of the client's
	// policy for this request.
	MaxRetries *int
	// OnRetry, when not nil, is called before each retry of this request.
	OnRetry func(RetryInfo)
}

type Client interface {
	Stream(ctx context.Context, req Request) (<-chan StreamEvent, error)
}
