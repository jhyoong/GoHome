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

func repairToolResults(logger *slog.Logger, sessionID string, msgs []common.Message, parkedID string) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for i := 0; i < len(msgs); i++ {
		msg := msgs[i]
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

		if k := slices.Index(useIDs, parkedID); parkedID != "" && k >= 0 {
			useIDs = useIDs[:k]
		}

		var recorded []common.Block
		if i+1 < len(msgs) && msgs[i+1].Role == common.RoleTool {
			recorded = msgs[i+1].Content
			i++
		}

		first := make(map[string]int, len(recorded))
		for j, b := range recorded {
			if _, seen := first[b.ToolUseID]; !seen && b.Kind == common.BlockToolResult {
				first[b.ToolUseID] = j
			}
		}
		used := make([]bool, len(recorded))
		content := make([]common.Block, 0, len(useIDs))
		for _, id := range useIDs {
			if j, ok := first[id]; ok {
				content = append(content, recorded[j])
				used[j] = true
				continue
			}
			logger.Warn("tool_use without result, adding synthetic result",
				"session", sessionID,
				"tool_use_id", id,
			)
			content = append(content, common.Block{
				Kind:       common.BlockToolResult,
				ToolUseID:  id,
				ResultText: skippedResultText,
				IsError:    true,
			})
		}
		for j, b := range recorded {
			if !used[j] {
				content = append(content, b)
			}
		}
		if len(content) > 0 {
			out = append(out, common.Message{Role: common.RoleTool, Content: content})
		}
	}
	return out
}

func (s *Session) repair(logger *slog.Logger) {
	parkedID := ""
	if s.Parked != nil {
		parkedID = s.Parked.ToolUseID
	}
	s.History = repairToolResults(logger, s.ID, s.History, parkedID)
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
