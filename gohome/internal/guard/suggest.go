package guard

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func Suggest(tool string, inputJSON []byte) (pattern, warning string) {
	if tool == "web_fetch" {
		return webFetchHost(inputJSON), ""
	}
	if tool != "shell" {
		return "", ""
	}

	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(inputJSON, &args); err != nil {
		return "", ""
	}

	tokens := strings.Fields(args.Command)
	if len(tokens) == 0 || hasControlChar(args.Command) || neverMatches(args.Command) {
		return "", ""
	}

	var pat string
	if isSudoCommand(args.Command) || needsFullCommand(tokens) {
		pat = "^" + regexp.QuoteMeta(strings.TrimSpace(args.Command)) + "$"
	} else {
		pat = "^" + regexp.QuoteMeta(buildPrefix(tokens))
	}
	warning, err := ValidatePattern(pat)
	if err != nil {
		return "", ""
	}
	return pat, warning
}

func leadingAssignments(tokens []string) int {
	n := 0
	for n < len(tokens) && isAssignment(tokens[n]) {
		n++
	}
	return n
}

func needsFullCommand(tokens []string) bool {
	n := leadingAssignments(tokens)
	if strings.ContainsAny(strings.Join(tokens[:n], " "), `'"\`) {
		return true
	}
	tokens = tokens[n:]
	if len(tokens) <= 1 {
		return true
	}
	name, base := normWord(tokens[0])
	if (name == "python" || name == "python3") && len(tokens) >= 3 && tokens[1] == "-m" {
		return false
	}
	if kind, _ := commandKind(name, base); kind != "" {
		return true
	}
	if _, ok := destructive[name]; ok {
		return true
	}
	if _, ok := destructive[base]; ok {
		return true
	}
	return false
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\t') || (r >= 0x7f && r <= 0x9f) || tools.IsBidiControl(r) {
			return true
		}
	}
	return false
}

func buildPrefix(tokens []string) string {
	if n := leadingAssignments(tokens); n > 0 {
		return strings.Join(tokens[:n], " ") + " " + buildPrefix(tokens[n:])
	}
	cmd, _ := normWord(tokens[0])

	switch cmd {
	case "npm", "pnpm", "yarn":
		if len(tokens) >= 3 && tokens[1] == "run" {
			return strings.Join(tokens[:3], " ")
		}
		return strings.Join(tokens[:min(2, len(tokens))], " ")

	case "python", "python3":
		return strings.Join(tokens[:min(3, len(tokens))], " ")

	default:
		return strings.Join(tokens[:min(2, len(tokens))], " ")
	}
}
