package guard

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
)

// Whitelist is the compiled, in-memory representation of merged global + project whitelists.
type Whitelist struct {
	tools       map[string]struct{}
	shell       []*regexp.Regexp
	hosts       []string // normalized web_fetch host rules
	warnings    []string
	projectPath string
	mu          sync.Mutex
}

// Compile merges global and project WhitelistFiles into a ready-to-use Whitelist.
// project entries are additive (union) on top of global entries.
// Every shell pattern is auto-anchored: a leading ^ is prepended when absent.
// Invalid or refused patterns (see ValidatePattern) are logged via slog.Warn, skipped,
// and reported by Warnings(); Compile never returns a
// non-nil error (signature kept for forward-compatibility and clarity).
func Compile(global, project WhitelistFile, projectPath string) (*Whitelist, error) {
	wl := &Whitelist{
		tools:       make(map[string]struct{}),
		projectPath: projectPath,
	}

	// Merge tool sets (global then project).
	for _, t := range global.Tools {
		wl.tools[t] = struct{}{}
	}
	for _, t := range project.Tools {
		wl.tools[t] = struct{}{}
	}

	// Merge shell patterns (global then project).
	for _, pat := range slices.Concat(global.Shell, project.Shell) {
		warn, err := ValidatePattern(pat)
		if err != nil {
			slog.Warn("guard: skipping shell pattern", "pattern", pat, "error", err)
			wl.warnings = append(wl.warnings, fmt.Sprintf("whitelist rule %q skipped: %v", pat, err))
			continue
		}
		if warn != "" {
			slog.Warn("guard: shell pattern is risky", "pattern", pat, "warning", warn)
		}
		re, err := compileShellPattern(pat)
		if err != nil {
			continue
		}
		wl.shell = append(wl.shell, re)
	}

	for _, rule := range slices.Concat(global.WebFetchHosts, project.WebFetchHosts) {
		host, err := NormalizeHost(rule)
		if err != nil {
			slog.Warn("guard: skipping web_fetch host", "host", rule, "error", err)
			wl.warnings = append(wl.warnings, fmt.Sprintf("whitelist web_fetch host %q skipped: %v", rule, err))
			continue
		}
		wl.hosts = append(wl.hosts, host)
	}

	return wl, nil
}

// Allows reports whether the given tool call is permitted by the whitelist.
// For tool == "shell", inputJSON must contain {"command": "..."} and the command is
// matched against compiled shell regexes.
// For tool == "web_fetch", the tool name or the URL's host must be listed.
// For any other tool, the tool name is looked up in the tools set.
func (w *Whitelist) Allows(tool string, inputJSON []byte) bool {
	if tool == "shell" {
		var args struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(inputJSON, &args); err != nil {
			return false
		}
		w.mu.Lock()
		patterns := w.shell
		w.mu.Unlock()
		// An unbalanced quote is caught by hasUnsafeForm.
		if neverMatches(args.Command) || hasUnsafeForm(args.Command) {
			return false
		}
		// A leading NAME=value word may only be allowed by a rule that names
		// it up to the "=", so a rule like "^ls.*" cannot match "ls=1 bash -c ...".
		var assign string
		if words, _ := splitWords(args.Command); len(words) > 0 && isAssignment(words[0]) {
			assign = assignmentWord.FindString(words[0])
		}
		for _, re := range patterns {
			if assign != "" && !strings.HasPrefix(rulePrefix(re), assign) {
				continue
			}
			if matchesWholeWord(re, args.Command) {
				return true
			}
		}
		return false
	}

	w.mu.Lock()
	_, ok := w.tools[tool]
	hosts := w.hosts
	w.mu.Unlock()
	if ok || tool != "web_fetch" {
		return ok
	}
	if host := webFetchHost(inputJSON); host != "" {
		for _, rule := range hosts {
			if hostMatches(rule, host) {
				return true
			}
		}
	}
	return false
}

// neverMatches reports whether no whitelist rule may allow cmd: it has a
// shell operator (hasShellOperator), an ANSI-C quote, or an unquoted { [ * or
// ?. $'...' decodes escapes (\x64, \055, \') and the others expand (braces,
// globs, subscripts) in ways the guard's checks do not see.
func neverMatches(cmd string) bool {
	return hasShellOperator(cmd) || strings.Contains(cmd, "$'") || unquotedExpansion(cmd) >= 0
}

// hasShellOperator reports whether cmd contains a character sequence that can
// chain, substitute, or redirect commands. Such commands are never auto-approved.
// A "${" is included: inside "${X#...}" the shell reads quotes differently from
// the quote scanners here, so a glob or flag could hide behind it.
func hasShellOperator(cmd string) bool {
	if hostGOOS == "windows" && strings.Contains(cmd, "(") {
		return true
	}
	return strings.ContainsAny(cmd, ";&|\n\r`<>") || strings.Contains(cmd, "$(") ||
		strings.Contains(cmd, "${")
}

// matchesWholeWord reports whether re matches a prefix of cmd that ends at a
// word boundary: the end of the command, a following space or tab, or a match
// that itself ends in a space or tab (e.g. the pattern "^git ").
func matchesWholeWord(re *regexp.Regexp, cmd string) bool {
	loc := re.FindStringIndex(cmd)
	if loc == nil {
		return false
	}
	end := loc[1]
	return end == len(cmd) || isBlank(cmd[end]) || (end > 0 && isBlank(cmd[end-1]))
}

// isBlank reports whether b is a space or a tab.
func isBlank(b byte) bool {
	return b == ' ' || b == '\t'
}

// Warnings returns one line per whitelist pattern that was skipped.
func (w *Whitelist) Warnings() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.warnings...)
}

// rulePrefix returns the literal text a compiled shell rule starts with, or
// "" when it starts with a regex part or a top-level alternation.
func rulePrefix(re *regexp.Regexp) string {
	parsed, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return ""
	}
	prefix, _ := literalPrefix(parsed.Simplify())
	return prefix
}
