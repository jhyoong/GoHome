package agent

import (
	"encoding/json"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

// Re-attach limits, counted as characters / 4 like the rest of compaction.
const (
	reattachSkillTokens = 5000
	reattachTotalTokens = 25000
)

// reattachCutNote ends a skill text cut at reattachSkillTokens.
const reattachCutNote = "\n[Cut at 5,000 tokens. Call the skill tool for the full text.]"

// skillLoadText is one load of a skill found in a history: its name and the
// text the model saw.
type skillLoadText struct {
	name, text string
}

// skillLoads returns every skill load in msgs, in order: successful skill
// tool results, /<skill-name> blocks and blocks re-attached by an earlier
// compaction.
func skillLoads(msgs []common.Message) []skillLoadText {
	var out []skillLoadText
	calls := map[string]string{} // tool_use ID -> skill name
	for _, msg := range msgs {
		for _, b := range msg.Content {
			switch {
			case b.Kind == common.BlockToolUse && b.ToolName == "skill":
				var in struct {
					Name string `json:"name"`
				}
				if json.Unmarshal([]byte(b.InputJSON), &in) == nil && in.Name != "" {
					calls[b.ToolUseID] = in.Name
				}
			case b.Kind == common.BlockToolResult && !b.IsError:
				if name, ok := calls[b.ToolUseID]; ok {
					out = append(out, skillLoadText{name, b.ResultText})
				}
			case b.Kind == common.BlockText && msg.Role == common.RoleUser:
				if name, text, ok := skills.ParseBlock(b.Text); ok {
					out = append(out, skillLoadText{name, text})
				}
			}
		}
	}
	return out
}

// reattachBlocks returns one text block per skill loaded in old and not in
// kept, most recently loaded first, each made with skills.MarkBlock and
// skills.ReattachMarker. The latest copy of each skill is used. A text over
// reattachSkillTokens is cut; skills past reattachTotalTokens are dropped.
func reattachBlocks(old, kept []common.Message) []common.Block {
	keptNames := map[string]bool{}
	for _, l := range skillLoads(kept) {
		keptNames[l.name] = true
	}
	loads := skillLoads(old)
	seen := map[string]bool{}
	var blocks []common.Block
	total := 0
	for _, l := range slices.Backward(loads) {
		if seen[l.name] || keptNames[l.name] {
			continue
		}
		seen[l.name] = true
		text := l.text
		if cut, ok := cutUTF8(text, reattachSkillTokens*4); ok {
			text = cut + reattachCutNote
		}
		if total+len(text) > reattachTotalTokens*4 {
			break
		}
		total += len(text)
		blocks = append(blocks, common.Block{Kind: common.BlockText, Text: skills.MarkBlock(skills.ReattachMarker, l.name, text)})
	}
	return blocks
}
