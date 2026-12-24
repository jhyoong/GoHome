package tui

import (
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

// historyToTimeline rebuilds timeline entries from saved session history. A
// tool call with no result is pending: Load leaves only a parked call and the
// calls after it open.
// Saved text is untrusted like live agent output, so it is sanitized.
func historyToTimeline(msgs []common.Message) []TimelineEntry {
	var entries []TimelineEntry
	for _, msg := range msgs {
		switch msg.Role {
		case common.RoleUser:
			var parts []string
			var refs []common.ImageRef
			var skillNotes []TimelineEntry
			for _, b := range msg.Content {
				if b.Kind == common.BlockText {
					if note, ok := skillNote(b.Text); ok {
						skillNotes = append(skillNotes, TimelineEntry{Kind: KindNotice, Text: note})
						continue
					}
				}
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
			entries = append(entries, skillNotes...)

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
						Status:    "pending",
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

// abandonedCallMsg is the result shown for a call a subagent was parked at when
// its parent went on without it.
const abandonedCallMsg = "Not run: the subagent stopped here to wait for you, and the main session went on without it."

// closeOpenCalls marks the tool calls in entries that have no result as not
// run.
func closeOpenCalls(entries []TimelineEntry) {
	for i := range entries {
		if e := &entries[i]; e.Kind == KindTool && !e.hasResult {
			e.ToolResult, e.hasResult, e.Status = abandonedCallMsg, true, toolStatus(true)
		}
	}
}

// imageLabels returns the sanitized chat line of each image.
func imageLabels(refs []common.ImageRef) []string {
	var labels []string
	for _, r := range refs {
		labels = append(labels, sanitizeText(r.Label()))
	}
	return labels
}

// skillNote returns the one-line notice shown in place of a skill block in a
// saved user message: a skill loaded with /<skill-name> or re-attached after
// compaction.
func skillNote(text string) (string, bool) {
	name, _, ok := skills.ParseBlock(text)
	if !ok {
		return "", false
	}
	if strings.HasPrefix(text, skills.ReattachMarker) {
		return "Skill re-attached: " + name, true
	}
	return skills.LoadedNotice(name), true
}
