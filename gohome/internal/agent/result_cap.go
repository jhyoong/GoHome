package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const (
	resultWindowShare = 4
	minResultBytes    = 1000
)

func resultLimit(contextWindow int) (tokens int) { return contextWindow / resultWindowShare }

func capResult(tool string, res tools.Result, earlier []common.Block, contextWindow int) tools.Result {
	if contextWindow <= 0 || writtenByUser(tool, res) {
		return res
	}
	limit := resultLimit(contextWindow)
	used := messageTokens(
		common.Message{Content: earlier},
		common.Message{Content: []common.Block{{Images: res.Images}}},
	)
	room := max(resultBytes(limit-used), minResultBytes)
	rule := cutRuleFor(tool)
	res.Content = cutResult(res.Content, room, rule.keepEnd, func(shown int) string {
		return fmt.Sprintf("[Cut: %d of %d bytes shown. The results of one reply together are limited to %d bytes with this context window. %s]",
			shown, len(res.Content), resultBytes(limit), rule.hint)
	})
	return res
}

func writtenByUser(tool string, res tools.Result) bool {
	return tool == "question" || strings.HasPrefix(res.Content, steerDeniedPrefix)
}

type cutRule struct {
	keepEnd bool
	hint    string
}

func cutRuleFor(tool string) cutRule {
	switch tool {
	case "shell":
		return cutRule{true, "If you need the rest, get it in smaller parts, for example with grep, head or tail."}
	case "subagent":
		return cutRule{true, "Resume the subagent to get the rest in smaller parts."}
	case "skill":
		return cutRule{false, "These instructions are incomplete. Read the rest of SKILL.md with the read tool before you follow them."}
	}
	return cutRule{false, "Call the tool again, alone or for a smaller part."}
}

func cutResult(text string, room int, keepEnd bool, note func(shown int) string) string {
	if len(text) <= room {
		return text
	}
	keep := room - len(note(len(text))) - len("\n\n")
	endLen := 0
	if keepEnd {
		endLen = keep / 2
	}
	start, end := startLines(text, keep-endLen), endLines(text, endLen)
	out := start + "\n" + note(len(start)+len(end))
	if end != "" {
		out += "\n" + end
	}
	return out
}

func startLines(text string, n int) string {
	cut, _ := cutUTF8(text, n)
	if i := strings.LastIndexByte(cut, '\n'); i >= n-n/4 {
		return cut[:i]
	}
	return cut
}

func endLines(text string, n int) string {
	from := len(text) - n
	for from < len(text) && !utf8.RuneStart(text[from]) {
		from++
	}
	cut := text[from:]
	if i := strings.IndexByte(cut, '\n'); i >= 0 && i < n/4 {
		return cut[i+1:]
	}
	return cut
}
