package openai

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type openaiToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type openaiTool struct {
	Type     string             `json:"type"`
	Function openaiToolFunction `json:"function"`
}

type openaiToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openaiToolCall struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Function openaiToolCallFunction `json:"function"`
}

type openaiTextMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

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
	_, _ = enc.Write(data)
	_ = enc.Close()
	return openaiImagePart{
		Type:     "image_url",
		ImageURL: openaiImageURL{URL: url.String()},
	}
}

type openaiAssistantMessage struct {
	Role      string           `json:"role"`
	Content   *string          `json:"content"`
	ToolCalls []openaiToolCall `json:"tool_calls,omitempty"`
}

type openaiToolMessage struct {
	Role       string `json:"role"`
	ToolCallID string `json:"tool_call_id"`
	Content    string `json:"content"`
}

type openaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openaiBody struct {
	Model              string              `json:"model"`
	Messages           []any               `json:"messages"`
	Tools              []openaiTool        `json:"tools,omitempty"`
	MaxTokens          int                 `json:"max_tokens,omitempty"`
	MaxCompletion      int                 `json:"max_completion_tokens,omitempty"`
	Stream             bool                `json:"stream"`
	StreamOptions      openaiStreamOptions `json:"stream_options"`
	ReasoningEffort    string              `json:"reasoning_effort,omitempty"`
	ChatTemplateKwargs map[string]any      `json:"chat_template_kwargs,omitempty"`
}

type bodyOptions struct {
	maxTokensField  string
	thinkingOffFlag bool
}

func buildOpenAIBody(req common.Request, opts bodyOptions) ([]byte, error) {
	if req.MaxTokens <= 0 {
		return nil, fmt.Errorf("openai: max_tokens must be > 0")
	}

	var msgs []any

	if !common.IsBlank(req.System) {
		msgs = append(msgs, openaiTextMessage{Role: "system", Content: req.System})
	}

	for _, m := range req.Messages {
		translated, err := translateMessage(m)
		if err != nil {
			return nil, err
		}
		if m.Role == common.RoleUser && len(msgs) > 0 && len(translated) > 0 {
			if prev, ok := msgs[len(msgs)-1].(openaiPartsMessage); ok && prev.fromTool {
				prev.Content = append(prev.Content, userParts(translated[0])...)
				prev.fromTool = false
				msgs[len(msgs)-1] = prev
				translated = translated[1:]
			}
		}
		if len(translated) > 0 {
			if u, ok := translated[0].(openaiTextMessage); ok && u.Content == "" {
				u.Content = common.EmptyMessageText
				translated[0] = u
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
			if !common.IsBlank(b.Text) {
				texts = append(texts, b.Text)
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
	text := strings.Join(textParts, "")
	blank := common.IsBlank(text)
	if blank {
		text = common.EmptyReplyText
	}
	if !blank || len(toolCalls) == 0 {
		msg.Content = &text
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
