package agent

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const (
	reattachSkillTokens = 5000
	reattachTotalTokens = 25000
)

var reattachCutNote = fmt.Sprintf("\n[Cut at %d tokens. Call the skill tool for the full text.]", reattachSkillTokens)

type skillLoadText struct {
	name, text string
}

func skillLoads(msgs []common.Message) []skillLoadText {
	var out []skillLoadText
	calls := map[string]string{}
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
				if name, ok := calls[b.ToolUseID]; ok && b.ResultText != tools.SkillAlreadyLoaded(name) {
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

func skillTextShown(history []common.Message, results []common.Block) func(text string) bool {
	return func(text string) bool {
		msgs := append(slices.Clip(history), common.Message{Role: common.RoleTool, Content: results})
		return slices.ContainsFunc(skillLoads(msgs), func(l skillLoadText) bool { return l.text == text })
	}
}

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
		text := cutWithNote(l.text, reattachSkillTokens*bytesPerToken, reattachCutNote)
		if total+len(text) > reattachTotalTokens*bytesPerToken {
			break
		}
		total += len(text)
		blocks = append(blocks, common.Block{Kind: common.BlockText, Text: skills.MarkBlock(skills.ReattachMarker, l.name, text)})
	}
	return blocks
}
