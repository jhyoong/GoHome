package anthropic

import (
	"encoding/json"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicCacheControl struct {
	Type string `json:"type"`
}

func ephemeral() *anthropicCacheControl { return &anthropicCacheControl{Type: "ephemeral"} }

type anthropicTextBlock struct {
	Type         string                 `json:"type"`
	Text         string                 `json:"text"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicToolUseBlock struct {
	Type         string                 `json:"type"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Input        json.RawMessage        `json:"input"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicToolResultBlock struct {
	Type         string                 `json:"type"`
	ToolUseID    string                 `json:"tool_use_id"`
	Content      any                    `json:"content"` // string, or []any with images
	IsError      bool                   `json:"is_error,omitempty"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      []byte `json:"data"` // encoding/json writes it as standard base64
}

type anthropicImageBlock struct {
	Type   string               `json:"type"`
	Source anthropicImageSource `json:"source"`
}

// imageBlock reads the saved copy. A missing copy becomes a text block.
func imageBlock(r common.ImageRef) any {
	data, err := r.Data()
	if err != nil {
		return anthropicTextBlock{Type: "text", Text: r.MissingText()}
	}
	return anthropicImageBlock{
		Type:   "image",
		Source: anthropicImageSource{Type: "base64", MediaType: r.MediaType, Data: data},
	}
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

// Budget mode sets BudgetTokens; adaptive mode sets Display.
type anthropicThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitempty"`
	Display      string `json:"display,omitempty"`
}

type anthropicOutputConfig struct {
	Effort string `json:"effort"`
}

type anthropicThinkingBlock struct {
	Type      string `json:"type"`
	Thinking  string `json:"thinking"`
	Signature string `json:"signature"`
}

// Data of a redacted_thinking block is sent back unchanged.
type anthropicRedactedThinkingBlock struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

type anthropicBody struct {
	Model     string             `json:"model"`
	System    any                `json:"system,omitempty"`
	Messages  []anthropicMessage `json:"messages"`
	Tools     []anthropicTool    `json:"tools,omitempty"`
	MaxTokens int                `json:"max_tokens"`
	Stream    bool               `json:"stream"`
	Thinking  *anthropicThinking `json:"thinking,omitempty"`

	OutputConfig *anthropicOutputConfig `json:"output_config,omitempty"`
}

// buildAnthropicBody translates a common.Request to Anthropic wire-format JSON.
func buildAnthropicBody(req common.Request, promptCache bool) ([]byte, error) {
	if req.MaxTokens <= 0 {
		return nil, fmt.Errorf("anthropic: max_tokens must be > 0")
	}

	msgs, err := translateMessages(req.Messages)
	if err != nil {
		return nil, err
	}

	var tools []anthropicTool
	for _, t := range req.Tools {
		tools = append(tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
	}

	body := anthropicBody{
		Model:     req.Model,
		Messages:  msgs,
		Tools:     tools,
		MaxTokens: req.MaxTokens,
		Stream:    true,
	}
	if promptCache {
		markLastBlock(msgs)
	}
	if req.System != "" {
		if promptCache {
			body.System = []anthropicTextBlock{{Type: "text", Text: req.System, CacheControl: ephemeral()}}
		} else {
			body.System = req.System
		}
	}
	switch req.Thinking {
	case common.ThinkingModeAdaptive:
		body.Thinking = &anthropicThinking{Type: "adaptive", Display: "summarized"}
	case common.ThinkingModeBudget:
		body.Thinking = &anthropicThinking{
			Type:         "enabled",
			BudgetTokens: req.ThinkingBudget,
		}
	}
	if req.ReasoningEffort != "" {
		body.OutputConfig = &anthropicOutputConfig{Effort: req.ReasoningEffort}
	}

	return json.Marshal(body)
}

// translateMessages converts common.Message slice to Anthropic wire messages.
// RoleTool messages become user-role messages containing tool_result blocks.
func translateMessages(msgs []common.Message) ([]anthropicMessage, error) {
	result := make([]anthropicMessage, 0, len(msgs))
	for _, m := range msgs {
		var am anthropicMessage
		var err error
		switch m.Role {
		case common.RoleTool:
			am, err = translateToolMessage(m)
		case common.RoleAssistant:
			am, err = translateAssistantMessage(m)
		default:
			am, err = translateUserMessage(m)
		}
		if err != nil {
			return nil, err
		}
		result = append(result, am)
	}
	return result, nil
}

func translateUserMessage(m common.Message) (anthropicMessage, error) {
	content := make([]any, 0, len(m.Content))
	for _, b := range m.Content {
		switch b.Kind {
		case common.BlockText:
			content = append(content, anthropicTextBlock{Type: "text", Text: b.Text})
		case common.BlockImage:
			if len(b.Images) == 0 {
				return anthropicMessage{}, fmt.Errorf("image block without image in user message")
			}
			for _, r := range b.Images {
				content = append(content, imageBlock(r))
			}
		default:
			return anthropicMessage{}, fmt.Errorf("unexpected block kind %q in user message", b.Kind)
		}
	}
	return anthropicMessage{Role: "user", Content: content}, nil
}

func translateAssistantMessage(m common.Message) (anthropicMessage, error) {
	content := make([]any, 0, len(m.Content))
	for _, b := range m.Content {
		switch b.Kind {
		case common.BlockText:
			content = append(content, anthropicTextBlock{Type: "text", Text: b.Text})
		case common.BlockThinking:
			content = append(content, anthropicThinkingBlock{Type: "thinking", Thinking: b.Text, Signature: b.Signature})
		case common.BlockRedactedThinking:
			content = append(content, anthropicRedactedThinkingBlock{Type: "redacted_thinking", Data: b.Data})
		case common.BlockToolUse:
			// The agent stores invalid input as {}, but input can be empty.
			inputRaw := json.RawMessage(b.InputJSON)
			if b.InputJSON == "" {
				inputRaw = json.RawMessage("{}")
			}
			content = append(content, anthropicToolUseBlock{
				Type:  "tool_use",
				ID:    b.ToolUseID,
				Name:  b.ToolName,
				Input: inputRaw,
			})
		default:
			return anthropicMessage{}, fmt.Errorf("unexpected block kind %q in assistant message", b.Kind)
		}
	}
	return anthropicMessage{Role: "assistant", Content: content}, nil
}

func translateToolMessage(m common.Message) (anthropicMessage, error) {
	content := make([]any, 0, len(m.Content))
	for _, b := range m.Content {
		if b.Kind != common.BlockToolResult {
			return anthropicMessage{}, fmt.Errorf("unexpected block kind %q in tool message", b.Kind)
		}
		var result any = b.ResultText
		if len(b.Images) > 0 {
			parts := make([]any, 0, len(b.Images)+1)
			if b.ResultText != "" {
				parts = append(parts, anthropicTextBlock{Type: "text", Text: b.ResultText})
			}
			for _, img := range b.Images {
				parts = append(parts, imageBlock(img))
			}
			result = parts
		}
		content = append(content, anthropicToolResultBlock{
			Type:      "tool_result",
			ToolUseID: b.ToolUseID,
			Content:   result,
			IsError:   b.IsError,
		})
	}
	return anthropicMessage{Role: "user", Content: content}, nil
}

// markLastBlock puts a cache breakpoint on the last content block of the last
// message. Thinking blocks cannot carry cache_control, so it walks back to the
// nearest block that can.
func markLastBlock(msgs []anthropicMessage) {
	if len(msgs) == 0 {
		return
	}
	content := msgs[len(msgs)-1].Content
	for i := len(content) - 1; i >= 0; i-- {
		switch b := content[i].(type) {
		case anthropicTextBlock:
			b.CacheControl = ephemeral()
			content[i] = b
			return
		case anthropicToolUseBlock:
			b.CacheControl = ephemeral()
			content[i] = b
			return
		case anthropicToolResultBlock:
			b.CacheControl = ephemeral()
			content[i] = b
			return
		}
	}
}
