package guard

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Suggest returns a suggested whitelist shell pattern for a given tool call,
// or "" for other tools or unparseable input. For web_fetch it returns the
// URL's host instead (see NormalizeHost).
//
// Pattern construction rule (applied after tokenizing the command on whitespace):
//
//  1. Other tool -> "".
//  2. Empty command -> "".
//  3. The exact full command, ending with "$", for: sudo commands,
//     interpreters and wrappers, destructive commands, python/python3 without
//     -m, and one-word commands.
//  4. Tokens[0] in {npm, pnpm, yarn} AND len>=3 AND tokens[1]=="run":
//     first 3 tokens (e.g. "npm run build"); otherwise first 2 tokens.
//  5. Tokens[0] in {python, python3} with -m: first 3 tokens
//     (e.g. "python -m pytest").
//  6. Tokens[0] in {git, go, cargo, docker, kubectl, make, pip, pip3}:
//     first 2 tokens.
//  7. Otherwise: first 2 tokens.
//
// Leading NAME=value tokens are skipped when choosing the rule above and kept
// in the suggestion (e.g. "GOFLAGS=-x go test ./..." -> "^GOFLAGS=-x go test").
// A value with a quote or backslash gives the exact full command.
//
// The result is "" when ValidatePattern refuses it (for example an interpreter
// run with a flag before the script word).
//
// Commands with a shell operator (see hasShellOperator) or an unquoted { or [
// get no suggestion:
// Allows never approves them, so the rule would never match.
//
// Commands with control characters other than tab get no suggestion: the
// TUI cannot show such a pattern faithfully.
//
// The result is regex-escaped and always prefixed with "^".
func Suggest(tool string, inputJSON []byte) string {
	if tool == "web_fetch" {
		return webFetchHost(inputJSON)
	}
	if tool != "shell" {
		return ""
	}

	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(inputJSON, &args); err != nil {
		return ""
	}

	tokens := strings.Fields(args.Command)
	if len(tokens) == 0 || hasControlChar(args.Command) || hasShellOperator(args.Command) ||
		unquotedBracket(args.Command) >= 0 {
		return ""
	}

	// Some commands get the exact full command: a prefix rule would
	// pre-approve far more than the user saw.
	var pat string
	if IsSudoCommand(args.Command) || needsFullCommand(tokens) {
		pat = "^" + regexp.QuoteMeta(strings.TrimSpace(args.Command)) + "$"
	} else {
		pat = "^" + regexp.QuoteMeta(buildPrefix(tokens))
	}
	if _, err := ValidatePattern(pat); err != nil {
		return ""
	}
	return pat
}

// leadingAssignments returns how many tokens at the start are NAME=value
// words.
func leadingAssignments(tokens []string) int {
	n := 0
	for n < len(tokens) && isAssignment(tokens[n]) {
		n++
	}
	return n
}

// needsFullCommand reports whether the suggestion must be the exact command.
func needsFullCommand(tokens []string) bool {
	n := leadingAssignments(tokens)
	if strings.ContainsAny(strings.Join(tokens[:n], " "), `'"\`) {
		return true // a quoted value can hold spaces, so token counts are off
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

// hasControlChar reports whether s contains a C0 control other than tab,
// DEL, a C1 control, or a bidi control (U+061C, U+200E, U+200F,
// U+202A-U+202E, U+2066-U+2069). Bidi controls can make a command look
// different from what runs. The list matches isBidi in the tui package.
func hasControlChar(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\t') || (r >= 0x7f && r <= 0x9f) ||
			r == 0x061c || r == 0x200e || r == 0x200f ||
			(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return true
		}
	}
	return false
}

// buildPrefix selects the appropriate token prefix for a shell command.
// Leading NAME=value tokens are kept in front of it.
func buildPrefix(tokens []string) string {
	if n := leadingAssignments(tokens); n > 0 {
		return strings.Join(tokens[:n], " ") + " " + buildPrefix(tokens[n:])
	}
	cmd := tokens[0]

	switch cmd {
	case "npm", "pnpm", "yarn":
		if len(tokens) >= 3 && tokens[1] == "run" {
			return join(tokens, 3)
		}
		return join(tokens, 2)

	case "python", "python3":
		return join(tokens, 3) // only reached with -m

	case "git", "go", "cargo", "docker", "kubectl", "make", "pip", "pip3":
		return join(tokens, 2)

	default:
		return join(tokens, 2)
	}
}

// join returns the first n tokens joined by spaces, capping at len(tokens).
func join(tokens []string, n int) string {
	if n > len(tokens) {
		n = len(tokens)
	}
	return strings.Join(tokens[:n], " ")
}
