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

	if hasControlChar(args.Command) {
		return "", ""
	}
	words, raw, _ := scanWords(args.Command)
	if len(words) == 0 {
		return "", ""
	}

	var pat string
	subshell := strings.HasPrefix(raw[0], "(")
	if n := prefixLen(words, raw); n != wholeCommand && !subshell && !isSudoCommand(args.Command) {
		pat = "^" + regexp.QuoteMeta(strings.Join(raw[:n], " "))
	} else {
		pat = "^" + regexp.QuoteMeta(strings.Join(raw, " ")) + "$"
	}
	warning, err := ValidatePattern(pat)
	if err != nil {
		return "", ""
	}
	re, err := compileShellPattern(pat)
	if err != nil || !allowedByAny([]*regexp.Regexp{re}, args.Command) {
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

const wholeCommand = 0

var leadingFlagsOf = map[string]map[string]struct{}{"git": gitGlobalFlags}

var leadingValueFlagsOf = map[string]map[string]struct{}{
	"git":  gitGlobalValueFlags,
	"go":   wordSet("-C"),
	"make": wordSet("-C --directory -f --file"),
}

func prefixLen(words, raw []string) int {
	n := leadingAssignments(words)
	if strings.ContainsAny(strings.Join(raw[:n], " "), `'"\`) {
		return wholeCommand
	}
	words = words[n:]
	if len(words) <= 1 {
		return wholeCommand
	}
	name, base := normWord(words[0])
	if (name == "python" || name == "python3") && len(words) >= 3 && words[1] == "-m" {
		return n + 3
	}
	if kind, _ := commandKind(name, base); kind != "" {
		return wholeCommand
	}
	if _, ok := destructive[name]; ok {
		return wholeCommand
	}
	if _, ok := destructive[base]; ok {
		return wholeCommand
	}
	switch name {
	case "npm", "pnpm", "yarn":
		if len(words) >= 3 && words[1] == "run" {
			return n + 3
		}
	case "git", "go", "make":
		rest, _ := skipFlags(words[1:], leadingFlagsOf[name], leadingValueFlagsOf[name])
		if len(rest) == 0 {
			return wholeCommand
		}
		return n + len(words) - len(rest) + 1
	}
	return n + 2
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\t') || (r >= 0x7f && r <= 0x9f) || tools.IsBidiControl(r) {
			return true
		}
	}
	return false
}
