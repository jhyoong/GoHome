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

type Whitelist struct {
	tools       map[string]struct{}
	shell       []*regexp.Regexp
	hosts       []string
	warnings    []string
	projectPath string
	mu          sync.Mutex
}

func Compile(global, project WhitelistFile, projectPath string) *Whitelist {
	wl := &Whitelist{
		tools:       make(map[string]struct{}),
		projectPath: projectPath,
	}

	for _, t := range global.Tools {
		wl.tools[t] = struct{}{}
	}
	for _, t := range project.Tools {
		wl.tools[t] = struct{}{}
	}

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

	return wl
}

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
		return allowedByAny(patterns, args.Command)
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

func allowedByAny(patterns []*regexp.Regexp, cmd string) bool {
	if neverMatches(cmd) {
		return false
	}
	words, raw, _ := scanWords(cmd)
	squeezed := strings.Join(raw, " ")
	var assign string
	if len(words) > 0 && isAssignment(words[0]) {
		assign = assignmentWord.FindString(words[0])
	}
	return slices.ContainsFunc(patterns, func(re *regexp.Regexp) bool {
		return (assign == "" || strings.HasPrefix(rulePrefix(re), assign)) &&
			(matchesWholeWord(re, squeezed) || matchesWholeWord(re, cmd))
	})
}

func neverMatches(cmd string) bool {
	return hasShellOperator(cmd) || hasUnsafeForm(cmd) || strings.Contains(cmd, "$'") || unquotedExpansion(cmd) >= 0
}

var powerShellRequotes = regexp.MustCompile("[\u2013-\u2015\u2018-\u201e]" + `|\\['"]|""|'[^']*"[^']*'|--%`)

func hasShellOperator(cmd string) bool {
	if hostGOOS == "windows" && (strings.Contains(cmd, "(") || powerShellRequotes.MatchString(cmd)) {
		return true
	}
	return strings.ContainsAny(cmd, ";&|\n\r`<>") || strings.Contains(cmd, "$(") ||
		strings.Contains(cmd, "${")
}

func matchesWholeWord(re *regexp.Regexp, cmd string) bool {
	loc := re.FindStringIndex(cmd)
	if loc == nil {
		return false
	}
	end := loc[1]
	return end == len(cmd) || isBlank(cmd[end]) || (end > 0 && isBlank(cmd[end-1]))
}

func isBlank(b byte) bool {
	return b == ' ' || b == '\t'
}

func (w *Whitelist) Warnings() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.warnings...)
}

func rulePrefix(re *regexp.Regexp) string {
	parsed, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return ""
	}
	prefix, _ := literalPrefix(parsed.Simplify())
	return prefix
}
