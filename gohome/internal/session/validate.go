package session

import (
	"log/slog"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func validateHistory(logger *slog.Logger, sessionID string, msgs []common.Message) {
	for i, msg := range msgs {
		for j, b := range msg.Content {
			if b.Kind != common.BlockThinking {
				continue
			}
			if b.Text == "" && b.Signature == "" {
				logger.Warn("empty thinking block",
					"session", sessionID,
					"message", i,
					"block", j,
				)
			}
		}
	}
}

const skippedResultText = "skipped: no result recorded"

const mayHaveRunResultText = "no result recorded: this call may or may not have run. Check before you repeat it."

func repairToolResults(logger *slog.Logger, sessionID string, msgs []common.Message, parkedID string, mayHaveRun map[string]bool) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for i := 0; i < len(msgs); i++ {
		msg := msgs[i]
		if msg.Role == common.RoleTool {
			for _, b := range msg.Content {
				warnNoCall(logger, sessionID, b.ToolUseID)
			}
			continue
		}
		out = append(out, msg)
		if msg.Role != common.RoleAssistant {
			continue
		}

		var useIDs []string
		for _, b := range msg.Content {
			if b.Kind == common.BlockToolUse {
				useIDs = append(useIDs, b.ToolUseID)
			}
		}
		if len(useIDs) == 0 {
			continue
		}

		firstOpen := len(useIDs)
		if k := slices.Index(useIDs, parkedID); parkedID != "" && k >= 0 {
			firstOpen = k
		}

		var recorded []common.Block
		if i+1 < len(msgs) && msgs[i+1].Role == common.RoleTool {
			recorded = msgs[i+1].Content
			i++
		}

		results := make(map[string][]common.Block, len(recorded))
		for _, b := range recorded {
			results[b.ToolUseID] = append(results[b.ToolUseID], b)
		}
		content := make([]common.Block, 0, len(useIDs))
		for j, id := range useIDs {
			if r := results[id]; len(r) > 0 {
				content = append(content, r[0])
				results[id] = r[1:]
				continue
			}
			if j >= firstOpen {
				continue
			}
			logger.Warn("tool_use without result, adding synthetic result",
				"session", sessionID,
				"tool_use_id", id,
			)
			text := skippedResultText
			if mayHaveRun[id] {
				text = mayHaveRunResultText
			}
			content = append(content, common.Block{
				Kind:       common.BlockToolResult,
				ToolUseID:  id,
				ResultText: text,
				IsError:    true,
			})
		}
		for id, unused := range results {
			for range unused {
				warnNoCall(logger, sessionID, id)
			}
		}
		if len(content) > 0 {
			out = append(out, common.Message{Role: common.RoleTool, Content: content})
		}
	}
	return out
}

const lostUserText = "[A user message is missing here. It could not be read from the session file.]"

func fillLostUserMessages(logger *slog.Logger, sessionID string, msgs []common.Message) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for i, msg := range msgs {
		if msg.Role == common.RoleAssistant && (i == 0 || msgs[i-1].Role == common.RoleAssistant) {
			logger.Warn("adding a placeholder for a lost user message", "session", sessionID, "message", i)
			out = append(out, common.Message{
				Role:    common.RoleUser,
				Content: []common.Block{{Kind: common.BlockText, Text: lostUserText}},
			})
		}
		out = append(out, msg)
	}
	return out
}

func warnNoCall(logger *slog.Logger, sessionID, id string) {
	logger.Warn("dropping a tool result without a call", "session", sessionID, "tool_use_id", id)
}

func (s *Session) repair(logger *slog.Logger) {
	parkedID := ""
	if s.Parked != nil {
		parkedID = s.Parked.ToolUseID
	}
	s.History = fillLostUserMessages(logger, s.ID, repairToolResults(logger, s.ID, s.History, parkedID, s.mayHaveRun))
}

func (s *Session) DropPark() {
	if s.Parked == nil {
		return
	}
	s.Parked = nil
	s.repair(slog.Default())
}

func lastCall(msgs []common.Message, id string) *common.Block {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != common.RoleAssistant {
			continue
		}
		for j, b := range msgs[i].Content {
			if b.Kind == common.BlockToolUse && b.ToolUseID == id {
				return &msgs[i].Content[j]
			}
		}
		return nil
	}
	return nil
}

func (s *Session) ParkedCall(children []*Session) *common.Block {
	if s.Parked == nil {
		return nil
	}
	if id := s.Parked.ChildID; id != "" {
		for _, child := range children {
			if child.ID == id {
				return child.ParkedCall(nil)
			}
		}
		return nil
	}
	return lastCall(s.History, s.Parked.ToolUseID)
}
