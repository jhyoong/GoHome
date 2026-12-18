package openai

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// openaiToolFunction is the function spec inside an OpenAI tool definition.
type openaiToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// openaiTool is the OpenAI wire shape for a tool definition.
type openaiTool struct {
	Type     string             `json:"type"`
	Function openaiToolFunction `json:"function"`
}

// openaiToolCallFunction is the function spec inside a tool_call.
type openaiToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// openaiToolCall is the OpenAI wire shape for a tool_call in an assistant message.
type openaiToolCall struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Function openaiToolCallFunction `json:"function"`
}

// openaiTextMessage is an OpenAI system-role or user-role message.
type openaiTextMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// openaiPartsMessage is a user-role message whose content is a list of text
// and image_url parts. fromTool marks the message made for tool result images.
type openaiPartsMessage struct {
	Role     string `json:"role"`
	Content  []any  `json:"content"`
	fromTool bool
}

type openaiTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type openaiImageURL struct {
	URL string `json:"url"`
}

type openaiImagePart struct {
	Type     string         `json:"type"`
	ImageURL openaiImageURL `json:"image_url"`
}

func textPart(s string) openaiTextPart { return openaiTextPart{Type: "text", Text: s} }

// imagePart reads the saved copy. A missing copy becomes a text part. The
// base64 text is encoded straight into the URL string, so it is made once.
func imagePart(r common.ImageRef) any {
	data, err := r.Data()
	if err != nil {
		return textPart(r.MissingText())
	}
	prefix := "data:" + r.MediaType + ";base64,"
	var url strings.Builder
	url.Grow(len(prefix) + base64.StdEncoding.EncodedLen(len(data)))
	url.WriteString(prefix)
	enc := base64.NewEncoder(base64.StdEncoding, &url)
	_, _ = enc.Write(data) // a strings.Builder write never fails
	_ = enc.Close()
	return openaiImagePart{
		Type:     "image_url",
		ImageURL: openaiImageURL{URL: url.String()},
	}
}

// openaiAssistantMessage is an OpenAI assistant-role message.
// Content may be null when tool_calls are present; use *string so we can set null.
type openaiAssistantMessage struct {
	Role      string           `json:"role"`
	Content   *string          `json:"content"`
	ToolCalls []openaiToolCall `json:"tool_calls,omitempty"`
}

// openaiToolMessage is an OpenAI tool-role message.
type openaiToolMessage struct {
	Role       string `json:"role"`
	ToolCallID string `json:"tool_call_id"`
	Content    string `json:"content"`
}

// openaiStreamOptions requests usage in the final stream chunk.
type openaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// openaiBody is the OpenAI wire shape for a chat completions request body.
type openaiBody struct {
	Model           string              `json:"model"`
	Messages        []any               `json:"messages"`
	Tools           []openaiTool        `json:"tools,omitempty"`
	MaxTokens       int                 `json:"max_tokens,omitempty"`
	MaxCompletion   int                 `json:"max_completion_tokens,omitempty"`
	Stream          bool                `json:"stream"`
	StreamOptions   openaiStreamOptions `json:"stream_options"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	// ChatTemplateKwargs is passed to the chat template by servers such as
	// llama.cpp and vLLM. Sent only when the model config opts in.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

// bodyOptions are the model config settings that shape the request body.
type bodyOptions struct {
	// maxTokensField names the request field for the output limit; empty
	// means max_tokens.
	maxTokensField string
	// thinkingOffFlag sends chat_template_kwargs.enable_thinking=false when
	// the request has thinking off.
	thinkingOffFlag bool
}

// buildOpenAIBody translates a common.Request to OpenAI chat completions wire-format JSON.
func buildOpenAIBody(req common.Request, opts bodyOptions) ([]byte, error) {
	if req.MaxTokens <= 0 {
		return nil, fmt.Errorf("openai: max_tokens must be > 0")
	}

	var msgs []any

	// Prepend system message if present.
	if req.System != "" {
		msgs = append(msgs, openaiTextMessage{Role: "system", Content: req.System})
	}

	for _, m := range req.Messages {
		translated, err := translateMessage(m)
		if err != nil {
			return nil, err
		}
		// The message made for tool result images joins a user message
		// that directly follows it.
		if m.Role == common.RoleUser && len(msgs) > 0 && len(translated) > 0 {
			if prev, ok := msgs[len(msgs)-1].(openaiPartsMessage); ok && prev.fromTool {
				prev.Content = append(prev.Content, userParts(translated[0])...)
				prev.fromTool = false
				msgs[len(msgs)-1] = prev
				translated = translated[1:]
			}
		}
		msgs = append(msgs, translated...)
	}

	var tools []openaiTool
	for _, t := range req.Tools {
		tools = append(tools, openaiTool{
			Type: "function",
			Function: openaiToolFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.InputSchema,
			},
		})
	}

	body := openaiBody{
		Model:           req.Model,
		Messages:        msgs,
		Tools:           tools,
		Stream:          true,
		ReasoningEffort: req.ReasoningEffort,
		StreamOptions: openaiStreamOptions{
			IncludeUsage: true,
		},
	}
	if opts.maxTokensField == config.MaxTokensFieldMaxCompletionTokens {
		body.MaxCompletion = req.MaxTokens
	} else {
		body.MaxTokens = req.MaxTokens
	}
	if opts.thinkingOffFlag && req.Thinking == common.ThinkingModeOff {
		body.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}

	return json.Marshal(body)
}

func translateMessage(m common.Message) ([]any, error) {
	switch m.Role {
	case common.RoleUser:
		return translateUserMessage(m)
	case common.RoleAssistant:
		return translateAssistantMessage(m)
	case common.RoleTool:
		return translateToolMessage(m)
	default:
		return nil, fmt.Errorf("openai: unknown role %q", m.Role)
	}
}

// userParts returns the content parts of a translated user message.
func userParts(msg any) []any {
	switch u := msg.(type) {
	case openaiPartsMessage:
		return u.Content
	case openaiTextMessage:
		if u.Content == "" {
			return nil
		}
		return []any{textPart(u.Content)}
	}
	return nil
}

func translateUserMessage(m common.Message) ([]any, error) {
	var texts []string
	var parts []any
	hasImage := false
	for _, b := range m.Content {
		switch b.Kind {
		case common.BlockText:
			texts = append(texts, b.Text)
			if b.Text != "" {
				parts = append(parts, textPart(b.Text))
			}
		case common.BlockImage:
			if len(b.Images) == 0 {
				return nil, fmt.Errorf("openai: image block without image in user message")
			}
			hasImage = true
			for _, r := range b.Images {
				parts = append(parts, imagePart(r))
			}
		default:
			return nil, fmt.Errorf("openai: unexpected block kind %q in user message", b.Kind)
		}
	}
	if hasImage {
		return []any{openaiPartsMessage{Role: "user", Content: parts}}, nil
	}
	return []any{openaiTextMessage{Role: "user", Content: strings.Join(texts, "\n")}}, nil
}

func translateAssistantMessage(m common.Message) ([]any, error) {
	var textParts []string
	var toolCalls []openaiToolCall

	for _, b := range m.Content {
		switch b.Kind {
		case common.BlockText:
			textParts = append(textParts, b.Text)
		case common.BlockThinking, common.BlockRedactedThinking:
			// OpenAI does not support thinking blocks; skip without emitting.
			// The thinking content is preserved in session history but not sent to OpenAI.
		case common.BlockToolUse:
			args := b.InputJSON
			if args == "" {
				args = "{}"
			}
			toolCalls = append(toolCalls, openaiToolCall{
				ID:   b.ToolUseID,
				Type: "function",
				Function: openaiToolCallFunction{
					Name:      b.ToolName,
					Arguments: args,
				},
			})
		default:
			return nil, fmt.Errorf("openai: unexpected block kind %q in assistant message", b.Kind)
		}
	}

	msg := openaiAssistantMessage{
		Role:      "assistant",
		ToolCalls: toolCalls,
	}
	// content stays nil (null in JSON) when only tool_calls are present.
	// A thinking-only turn sends "" rather than null.
	if len(textParts) > 0 || len(toolCalls) == 0 {
		s := strings.Join(textParts, "")
		msg.Content = &s
	}
	return []any{msg}, nil
}

func translateToolMessage(m common.Message) ([]any, error) {
	if len(m.Content) == 0 {
		return nil, fmt.Errorf("openai: tool message has no content blocks")
	}
	var msgs []any
	var imageParts []any
	for _, b := range m.Content {
		if b.Kind != common.BlockToolResult {
			return nil, fmt.Errorf("openai: unexpected block kind %q in tool message", b.Kind)
		}
		for _, img := range b.Images {
			imageParts = append(imageParts,
				textPart("Image from tool result "+b.ToolUseID+": "+img.Name()), imagePart(img))
		}
		// The OpenAI wire has no error flag, so an error result says so in
		// its text, once.
		content := b.ResultText
		if b.IsError && !strings.HasPrefix(content, "Error: ") {
			content = "Error: " + content
		}
		msgs = append(msgs, openaiToolMessage{
			Role:       "tool",
			ToolCallID: b.ToolUseID,
			Content:    content,
		})
	}
	if len(imageParts) > 0 {
		msgs = append(msgs, openaiPartsMessage{Role: "user", Content: imageParts, fromTool: true})
	}
	return msgs, nil
}
