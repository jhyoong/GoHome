package tui

import (
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// historyToTimeline rebuilds timeline entries from saved session history.
// Saved text is untrusted like live agent output, so it is sanitized.
func historyToTimeline(msgs []common.Message) []TimelineEntry {
	var entries []TimelineEntry
	for _, msg := range msgs {
		switch msg.Role {
		case common.RoleUser:
			var parts []string
			var refs []common.ImageRef
			for _, b := range msg.Content {
				if b.Kind == common.BlockText && b.Text != "" {
					parts = append(parts, sanitizeText(b.Text))
				}
				if b.Kind == common.BlockImage {
					refs = append(refs, b.Images...)
				}
			}
			if len(parts) > 0 || len(refs) > 0 {
				entries = append(entries, TimelineEntry{
					Kind:   KindUser,
					Text:   strings.Join(parts, "\n"),
					Images: imageLabels(refs),
				})
			}

		case common.RoleAssistant:
			for _, b := range msg.Content {
				switch b.Kind {
				case common.BlockThinking:
					entries = append(entries, TimelineEntry{
						Kind:     KindThinking,
						Text:     sanitizeText(b.Text),
						Expanded: true, // fully shown by default; Enter collapses
					})
				case common.BlockText:
					entries = append(entries, TimelineEntry{
						Kind: KindAssistant,
						Text: sanitizeText(b.Text),
					})
				case common.BlockToolUse:
					entries = append(entries, TimelineEntry{
						Kind:      KindTool,
						ToolName:  sanitizeText(b.ToolName),
						ToolUseID: b.ToolUseID,
						Text:      sanitizeText(b.InputJSON),
						Status:    "success",
					})
				}
			}
			if notice := common.TokenLimitNotice(msg.StopReason); notice != "" {
				entries = append(entries, TimelineEntry{Kind: KindNotice, Text: notice})
			}

		case common.RoleTool:
			for _, b := range msg.Content {
				if b.Kind != common.BlockToolResult {
					continue
				}
				result := capToolOutput(sanitizeText(b.ResultText))
				if e := pendingToolEntry(entries, b.ToolUseID); e != nil {
					e.ToolResult = result
					e.hasResult = true
					e.Status = toolStatus(b.IsError)
					continue
				}
				entries = append(entries, TimelineEntry{
					Kind:       KindTool,
					ToolUseID:  b.ToolUseID,
					ToolResult: result,
					hasResult:  true,
					Status:     toolStatus(b.IsError),
				})
			}
		}
	}
	return entries
}

// imageLabels returns the sanitized chat line of each image.
func imageLabels(refs []common.ImageRef) []string {
	var labels []string
	for _, r := range refs {
		labels = append(labels, sanitizeText(r.Label()))
	}
	return labels
}
