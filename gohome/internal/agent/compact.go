package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// CompactConfig controls automatic context compaction.
type CompactConfig struct {
	Enabled    bool
	Mode       string  // "percentage" or "leftover"
	TriggerPct float64 // fraction (0..1) of context window that triggers compaction
	Leftover   int     // minimum remaining tokens before triggering (leftover mode)
}

// shouldCompact returns true when the given usage indicates the context
// is full enough to warrant compaction. contextWindow is the active model's
// window, read from the session state so a model switch takes effect.
func (cfg CompactConfig) shouldCompact(usage common.Usage, contextWindow int) bool {
	if !cfg.Enabled || contextWindow <= 0 {
		return false
	}
	used := usage.InputTokens + usage.CacheReadTokens + usage.CacheWriteTokens + usage.OutputTokens
	switch cfg.Mode {
	case "percentage":
		return float64(used)/float64(contextWindow) >= cfg.TriggerPct
	case "leftover":
		return (contextWindow - used) < cfg.Leftover
	}
	return false
}

const minCompactMessages = 4

// compactWait records a rejected compaction: compact skips sessionID until its
// history has at least minLen messages.
type compactWait struct {
	sessionID string
	minLen    int
}

// compact sends older conversation history to the LLM for summarization,
// keeps the first 2 messages (stable prefix for prompt caching) and the
// last ~4 messages (recent turns) intact, summarizes everything in between,
// and rebuilds History as: stablePrefix + summary + recentMessages.
// Persists a Compaction event and emits an EventCompacted to the frontend.
func (a *Agent) compact(ctx context.Context, sess *session.Session) error {
	if len(sess.History) < minCompactMessages {
		return nil
	}
	// After a rejected summary, wait until the messages kept as recent then
	// are part of what gets summarized, so the same request is not repeated
	// on every turn.
	if w := a.compactWait; w.sessionID == sess.ID && len(sess.History) < w.minLen {
		return nil
	}

	prompt := a.CompactPrompt
	if prompt == "" {
		prompt = defaultCompactPrompt
	}

	keepCount := 4
	prefixCount := 2

	// If the last message of the prefix is an assistant with tool_use blocks,
	// shrink the prefix so it doesn't orphan the tool_use.
	if prefixCount > 0 && prefixCount < len(sess.History) {
		last := sess.History[prefixCount-1]
		if last.Role == common.RoleAssistant {
			hasToolUse := false
			for _, b := range last.Content {
				if b.Kind == common.BlockToolUse {
					hasToolUse = true
					break
				}
			}
			if hasToolUse {
				prefixCount = 0
			}
		}
	}

	// Need at least: prefix + 1 message to summarize + keepCount recent
	minRequired := prefixCount + 1 + keepCount
	if len(sess.History) < minRequired {
		return nil
	}

	splitIdx := len(sess.History) - keepCount

	// Don't split a tool-use/tool-result pair: if splitIdx lands on a
	// RoleTool message, include its preceding assistant message too. Step back
	// over every consecutive RoleTool message, not just one.
	for splitIdx > 0 && sess.History[splitIdx].Role == common.RoleTool {
		splitIdx--
	}

	if splitIdx <= prefixCount {
		return nil
	}

	stablePrefix := make([]common.Message, prefixCount)
	copy(stablePrefix, sess.History[:prefixCount])

	oldMessages := sess.History[prefixCount:splitIdx]
	recentMessages := make([]common.Message, len(sess.History[splitIdx:]))
	copy(recentMessages, sess.History[splitIdx:])

	beforeTokens := 0
	beforeChars := 0
	for _, msg := range oldMessages {
		for _, b := range msg.Content {
			beforeTokens += len(b.Text) / 4
			beforeTokens += len(b.InputJSON) / 4
			beforeTokens += len(b.ResultText) / 4
			beforeChars += len(b.Text) + len(b.InputJSON) + len(b.ResultText)
		}
	}

	ms := a.State.ModelSettings()
	maxTokens := 4096
	if ms.MaxTokens > 0 {
		maxTokens = ms.MaxTokens
	}

	req := common.Request{
		Model:     ms.Name,
		System:    prompt,
		Messages:  summaryRequestMessages(oldMessages),
		MaxTokens: maxTokens,
		OnRetry:   a.retryNotice(sess.ID),
	}

	client := a.State.Client()
	if client == nil {
		return ErrNoClient
	}
	events, err := client.Stream(ctx, req)
	if err != nil {
		return err
	}

	var sb strings.Builder
	turnDone := false
	stopReason := ""
	for ev := range events {
		switch ev.Kind {
		case common.EventTextDelta:
			sb.WriteString(ev.TextDelta)
		case common.EventTurnDone:
			turnDone = true
			stopReason = ev.StopReason
		case common.EventError:
			return ev.Err
		}
	}
	// Apply the summary only if the stream completed and was not cancelled;
	// otherwise it may be cut off. Keep the full history.
	if err := ctx.Err(); err != nil {
		return err
	}
	if !turnDone {
		return common.ErrStreamEndedEarly
	}
	summary := sb.String()

	// Keep the full history when the summary is unusable or gains nothing.
	reject := ""
	switch {
	case stopReason == "max_tokens" || stopReason == "length":
		reject = "the summary was cut off at the output token limit (" + stopReason + ")"
	case summary == "":
		reject = "the summary was empty"
	case len(summary) >= beforeChars:
		reject = "the summary was not shorter than the messages it replaces"
	}
	if reject != "" {
		slog.Warn("compact: summary rejected, keeping full history", "reason", reject)
		a.compactWait = compactWait{sessionID: sess.ID, minLen: len(sess.History) + len(recentMessages)}
		a.Frontend.Emit(sess.ID, Event{
			Kind:      EventNotice,
			SessionID: sess.ID,
			Notice:    "Compaction skipped: " + reject + ". Keeping the full history.",
		})
		return nil
	}
	a.compactWait = compactWait{}

	summaryMsg := common.Message{
		Role: common.RoleUser,
		Content: []common.Block{
			{Kind: common.BlockText, Text: session.CompactSummaryPrefix + summary},
		},
	}

	sess.History = make([]common.Message, 0, len(stablePrefix)+1+len(recentMessages))
	sess.History = append(sess.History, stablePrefix...)
	sess.History = append(sess.History, summaryMsg)
	sess.History = append(sess.History, recentMessages...)

	afterTokens := len(summary) / 4

	if w := a.State.Writer(); w != nil {
		w.Emit(session.Compaction{
			BeforeTokens: beforeTokens,
			AfterTokens:  afterTokens,
			Summary:      summary,
			History:      sess.History,
		})
	}

	a.Frontend.Emit(sess.ID, Event{
		Kind:          EventCompacted,
		SessionID:     sess.ID,
		CompactBefore: beforeTokens,
		CompactAfter:  afterTokens,
	})

	return nil
}

// summaryRequestMessages builds the messages for the summary request: the old
// messages without tool blocks, ending with a user message that asks for the
// summary. If the old messages already end with a user message, the ask is
// added to it, so roles still alternate.
func summaryRequestMessages(old []common.Message) []common.Message {
	msgs := stripToolBlocks(old)
	ask := common.Block{Kind: common.BlockText, Text: compactRequestText}
	if n := len(msgs); n > 0 && msgs[n-1].Role == common.RoleUser {
		msgs[n-1].Content = append(msgs[n-1].Content, ask)
		return msgs
	}
	return append(msgs, common.Message{Role: common.RoleUser, Content: []common.Block{ask}})
}

// stripToolBlocks converts tool_use and tool_result blocks to plain text,
// and converts RoleTool messages to RoleUser, so the summarization request
// can be sent without a tools definition.
func stripToolBlocks(msgs []common.Message) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for _, msg := range msgs {
		role := msg.Role
		if role == common.RoleTool {
			role = common.RoleUser
		}
		var blocks []common.Block
		for _, b := range msg.Content {
			switch b.Kind {
			case common.BlockToolUse:
				blocks = append(blocks, common.Block{
					Kind: common.BlockText,
					Text: fmt.Sprintf("[Tool call: %s(%s)]", b.ToolName, b.InputJSON),
				})
			case common.BlockToolResult:
				blocks = append(blocks, common.Block{
					Kind: common.BlockText,
					Text: fmt.Sprintf("[Result: %s]", b.ResultText),
				})
			default:
				blocks = append(blocks, b)
			}
		}
		out = append(out, common.Message{Role: role, Content: blocks})
	}
	return out
}

const defaultCompactPrompt = `You are summarizing a coding assistant conversation for context compaction.
Produce a concise summary that preserves:
- The user's current goal and any sub-tasks
- Key decisions made and their reasoning
- File paths and code changes discussed or made
- Any pending work or unresolved issues
- Tool results that are still relevant

Be factual and specific. Do not add commentary or analysis.
Write the summary as a narrative, not a bulleted list.`

// compactRequestText ends the summary request, so the model summarizes the
// conversation instead of continuing it.
const compactRequestText = "Summarize the conversation above, following the instructions in the system prompt. Reply with the summary only. Do not call tools or continue the conversation."
