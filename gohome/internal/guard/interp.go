package guard

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
)

func wordSet(words string) map[string]struct{} {
	m := make(map[string]struct{})
	for _, w := range strings.Fields(words) {
		m[w] = struct{}{}
	}
	return m
}

var interpreters = wordSet("bash sh zsh dash ksh fish pwsh powershell cmd python python3 node deno bun perl ruby php lua awk gawk mawk osascript rscript julia tclsh wish")

var destructive = wordSet("rm rmdir mv dd chmod chown kill pkill killall shred truncate mkfs")

var codeFlags = []string{"-c", "-e", "-E", "-r", "-p", "--eval", "--command", "-Command", "-command", "-EncodedCommand", "-encodedcommand"}

func stripQuotes(s string) string {
	return strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(s)
}

func normWord(w string) (name, unversioned string) {
	if hostGOOS == "windows" {
		w = strings.ReplaceAll(w, `\`, "/")
	}
	w = stripQuotes(w)
	if i := strings.LastIndex(w, "/"); i >= 0 {
		w = w[i+1:]
	}
	w = strings.TrimSuffix(strings.ToLower(w), ".exe")
	return w, strings.TrimRight(w, "0123456789.")
}

func variants(name string) []string {
	return []string{name, `\` + name, "/bin/" + name, "/usr/bin/" + name,
		strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:], name + ".exe"}
}

func refusal(pat, name string) error {
	return fmt.Errorf("%q would let %s run any code", pat, name)
}

func ValidatePattern(pat string) (re *regexp.Regexp, warning string, err error) {
	re, err = compileShellPattern(pat)
	if err != nil {
		return nil, "", err
	}
	if name := runsCodeDirectly(re); name != "" {
		return nil, "", refusal(pat, name)
	}

	source := strings.TrimPrefix(pat, "^")
	parsed, err := syntax.Parse("^"+source, syntax.Perl)
	if err != nil {
		return nil, "", err
	}
	text := strings.ReplaceAll(source, `\`, "")
	if hidesAssignment(text) {
		return nil, "", refusal(pat, "any command")
	}
	raw, _ := splitWords(text)
	if len(raw) > 0 && isAssignment(raw[0]) {
		if _, err := (literalWords{words: raw, lastComplete: true}).check(0, pat); err != nil {
			return nil, "", err
		}
	}
	branches := []*syntax.Regexp{parsed}
	if parsed.Op == syntax.OpAlternate {
		branches = parsed.Sub
	}
	for _, branch := range branches {
		w, err := checkBranch(branch, pat)
		if err != nil {
			return nil, "", err
		}
		warning = cmp.Or(warning, w)
	}
	return re, warning, nil
}

func runsCodeDirectly(re *regexp.Regexp) (name string) {
	for _, name := range slices.Concat(sortedKeys(interpreters), sortedKeys(wrappers)) {
		for _, w := range variants(name) {
			if matchesWholeWord(re, w) {
				return name
			}
			for _, f := range codeFlags {
				if matchesWholeWord(re, w+" "+f+" x") {
					return name
				}
			}
		}
	}
	return ""
}

func checkBranch(raw *syntax.Regexp, pat string) (warning string, err error) {
	br := raw.Simplify()
	prefix, complete := literalPrefix(br)
	words, open := splitWords(prefix)
	lw := literalWords{
		words:        words,
		lastComplete: !open && (complete || strings.HasSuffix(prefix, " ") || strings.HasSuffix(prefix, "\t")),
		loose:        isLoose(raw) || isLoose(br),
	}
	warning, err = lw.check(0, pat)
	if err == nil && complete && endsAtTextEnd(br) {
		warning = exactRuleWarning(words)
	}
	return warning, err
}

type literalWords struct {
	words        []string
	lastComplete bool
	loose        bool
}

func (lw literalWords) isComplete(i int) bool {
	return i < len(lw.words)-1 || (i == len(lw.words)-1 && lw.lastComplete)
}

var assignmentWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[[^\]]*\])?\+?=`)

func isAssignment(w string) bool {
	return assignmentWord.MatchString(w)
}

func isWrapperArg(words []string, i, j int, cmd string) bool {
	w := words[j]
	if strings.HasPrefix(w, "-") || strings.Contains(w, "=") || numberOrVariable.MatchString(w) {
		return true
	}
	isNotFlag := func(w string) bool { return !strings.HasPrefix(w, "-") }
	return cmd == "taskset" && hexMaskWord.MatchString(w) && !slices.ContainsFunc(words[i+1:j], isNotFlag)
}

var envBoolFlags = wordSet("-i -0 --ignore-environment --null")

func isFlagValue(words []string, i, j int, cmd string) bool {
	if j-1 <= i {
		return false
	}
	p := words[j-1]
	if !strings.HasPrefix(p, "-") || strings.Contains(p, "=") {
		return false
	}
	if _, ok := envBoolFlags[p]; ok && cmd == "env" {
		return false
	}
	return true
}

func escapeChar() rune {
	if hostGOOS == "windows" {
		return '`'
	}
	return '\\'
}

func splitWords(s string) (words []string, open bool) {
	words, _, open = scanWords(s)
	return words, open
}

func scanWords(s string) (words, raw []string, open bool) {
	var sb strings.Builder
	start := -1
	var quote rune
	escaped := false
	escape := escapeChar()
	end := func(i int) {
		if start >= 0 {
			words, raw = append(words, sb.String()), append(raw, s[start:i])
			sb.Reset()
			start = -1
		}
	}
	for i, r := range s {
		if (r == ' ' || r == '\t') && quote == 0 && !escaped {
			end(i)
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case escaped:
			sb.WriteRune(r)
			escaped = false
		case r == '$' && quote == 0 && (strings.HasPrefix(s[i+1:], "'") || strings.HasPrefix(s[i+1:], `"`)):
		case quote != 0 && r == quote:
			quote = 0
		case r == escape && quote != '\'':
			escaped = true
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		default:
			sb.WriteRune(r)
		}
	}
	end(len(s))
	return words, raw, quote != 0 || escaped
}

func (lw literalWords) check(i int, pat string) (warning string, err error) {
	if i >= len(lw.words) {
		return "", refusal(pat, "any command")
	}
	if isAssignment(lw.words[i]) {
		return lw.checkAssignments(i, pat)
	}
	name, base := normWord(lw.words[i])
	kind, cmd := commandKind(name, base)
	switch {
	case !lw.isComplete(i):
		if kind == "" {
			cmd = programsStartingWith(name)
		}
		if cmd != "" {
			return "", refusal(pat, cmd)
		}
	case kind == "interpreter":
		return lw.checkInterpreter(i, cmd, pat)
	case kind == "wrapper":
		return lw.checkWrapper(i, cmd, pat)
	}
	return "", nil
}

func (lw literalWords) checkAssignments(i int, pat string) (warning string, err error) {
	for ; i < len(lw.words) && isAssignment(lw.words[i]); i++ {
		if !lw.isComplete(i) {
			return "", refusal(pat, "any command")
		}
	}
	if i < len(lw.words) && !lw.isComplete(i) && lw.loose {
		return "", refusal(pat, "any command")
	}
	return lw.check(i, pat)
}

func programsStartingWith(prefix string) string {
	names := slices.Concat(sortedKeys(interpreters), sortedKeys(wrappers))
	names = slices.DeleteFunc(names, func(n string) bool { return !strings.HasPrefix(n, prefix) })
	slices.Sort(names)
	return strings.Join(slices.Compact(names), ", ")
}

func (lw literalWords) checkInterpreter(i int, cmd, pat string) (warning string, err error) {
	for j := i + 1; j < len(lw.words); j++ {
		w := lw.words[j]
		isFlag := strings.HasPrefix(w, "-") ||
			(strings.HasPrefix(w, "/") && (cmd == "cmd" || cmd == "pwsh" || cmd == "powershell"))
		if !isFlag {
			if !lw.isComplete(j) && (lw.loose || lw.words[j-1] == "-m") {
				break
			}
			return runsCodeWarning(cmd), nil
		}
		if w != "-m" || (cmd != "python" && cmd != "python3") {
			break
		}
	}
	return "", refusal(pat, cmd)
}

func (lw literalWords) checkWrapper(i int, cmd, pat string) (warning string, err error) {
	if cmd == "eval" {
		return "", refusal(pat, cmd)
	}
	for j := i + 1; j < len(lw.words); j++ {
		if isWrapperArg(lw.words, i, j, cmd) {
			continue
		}
		flagValue := isFlagValue(lw.words, i, j, cmd)
		if !flagValue && !lw.isComplete(j) && lw.loose {
			break
		}
		if _, err := lw.check(j, pat); err != nil {
			return "", err
		}
		if !flagValue {
			return runsCodeWarning(cmd), nil
		}
	}
	return "", refusal(pat, cmd)
}

func commandKind(name, base string) (kind, matched string) {
	for _, n := range []string{name, base} {
		if _, ok := wrappers[n]; ok {
			return "wrapper", n
		}
		if _, ok := interpreters[n]; ok {
			return "interpreter", n
		}
	}
	return "", ""
}

func runsCodeWarning(name string) string {
	return "this rule lets " + name + " run code from its arguments"
}

func exactRuleWarning(words []string) string {
	for _, i := range commandStarts(words) {
		if _, cmd := commandKind(normWord(words[i])); cmd == "xargs" {
			return runsCodeWarning(cmd)
		}
	}
	return ""
}

func endsAtTextEnd(re *syntax.Regexp) bool {
	return re.Op == syntax.OpConcat && re.Sub[len(re.Sub)-1].Op == syntax.OpEndText
}

func sortedKeys(m map[string]struct{}) []string {
	return slices.Sorted(maps.Keys(m))
}

var findUnsafe = wordSet("-fls -exec -execdir -ok -okdir -delete -fprint -fprint0 -fprintf")

func hasUnsafeForm(cmd string) bool {
	words, open := splitWords(cmd)
	if open {
		return true
	}
	for _, i := range commandStarts(words) {
		if unsafeAt(words, i) {
			return true
		}
	}
	return false
}

func commandStarts(words []string) []int {
	seen := make(map[int]bool)
	var out []int
	var walk func(i int)
	walk = func(i int) {
		for i < len(words) && isAssignment(words[i]) {
			i++
		}
		if i >= len(words) || seen[i] {
			return
		}
		seen[i] = true
		out = append(out, i)
		kind, cmd := commandKind(normWord(words[i]))
		if kind != "wrapper" {
			return
		}
		for j := i + 1; j < len(words); j++ {
			if isWrapperArg(words, i, j, cmd) {
				continue
			}
			walk(j)
			if !isFlagValue(words, i, j, cmd) {
				return
			}
		}
	}
	walk(0)
	return out
}

func unsafeAt(words []string, i int) bool {
	if _, ok := keywords[words[i]]; ok {
		return true
	}
	name, _ := normWord(words[i])
	switch name {
	case "find":
		for _, f := range words[i+1:] {
			if _, bad := findUnsafe[f]; bad {
				return true
			}
		}
	case "git":
		return gitUnsafe(words[i+1:])
	}
	return false
}

func gitUnsafe(args []string) bool {
	args, known := skipFlags(args, gitGlobalFlags, gitGlobalValueFlags)
	if !known {
		return true
	}
	if len(args) == 0 {
		return false
	}
	return gitRunsProgram(args[0], args[1:]) ||
		slices.ContainsFunc(args[1:], func(arg string) bool { return gitUnsafeArg(args[0], arg) })
}

func skipFlags(args []string, flags, valueFlags map[string]struct{}) (rest []string, known bool) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if _, ok := flags[args[0]]; ok {
			args = args[1:]
			continue
		}
		flag, _, attached := strings.Cut(args[0], "=")
		if _, ok := valueFlags[flag]; !ok {
			return args, false
		}
		args = args[1:]
		if !attached && len(args) > 0 {
			args = args[1:]
		}
	}
	return args, true
}

var gitProgramRunners = wordSet("difftool mergetool filter-branch filter-repo send-email merge-index instaweb web--browse remote-ext")

var gitProgramRunnersOf = map[string]map[string]struct{}{
	"bisect":            wordSet("run view visualize"),
	"submodule":         wordSet("foreach"),
	"submodule--helper": wordSet("foreach"),
}

func gitRunsProgram(sub string, args []string) bool {
	if _, ok := gitProgramRunners[sub]; ok {
		return true
	}
	if sub == "config" {
		return !gitConfigReads(args)
	}
	i := slices.IndexFunc(args, func(arg string) bool { return !strings.HasPrefix(arg, "-") })
	if i < 0 {
		return false
	}
	_, ok := gitProgramRunnersOf[sub][args[i]]
	return ok
}

var gitConfigFlags = wordSet("--global --local --system --worktree --show-origin --show-scope --name-only --null -z --includes --no-includes --bool --int --path")

var gitConfigValueFlags = wordSet("--file -f --blob --type")

var gitConfigReaders = wordSet("--get --get-all --get-regexp --get-urlmatch --get-color --get-colorbool --list -l get list")

func gitConfigReads(args []string) bool {
	args, _ = skipFlags(args, gitConfigFlags, gitConfigValueFlags)
	if len(args) == 0 {
		return true
	}
	if _, ok := gitConfigReaders[args[0]]; ok {
		return true
	}
	return len(args) == 1 && !strings.HasPrefix(args[0], "-") && strings.Contains(args[0], ".")
}

var gitGlobalFlags = wordSet("--no-pager -P --bare --no-replace-objects --no-lazy-fetch --no-optional-locks --no-advice --literal-pathspecs --glob-pathspecs --noglob-pathspecs --icase-pathspecs --version -v --help -h --html-path --man-path --info-path")

var gitGlobalValueFlags = wordSet("-C --git-dir --work-tree --namespace --attr-source")

var gitUnsafeLong = []string{
	"--output", "--output-directory", "--exec", "--upload-pack", "--receive-pack",
	"--ext-diff", "--textconv", "--open-files-in-pager", "--config",
}

var gitUnsafeLongOf = map[string][]string{
	"clone":   {"--template"},
	"init":    {"--template"},
	"init-db": {"--template"},
	"svn":     {"--authors-prog"},
	"daemon":  {"--access-hook"},
}

var gitUnsafeShort = map[string]string{
	"format-patch": "o",
	"archive":      "o",
	"clone":        "uc",
	"rebase":       "x",
	"grep":         "O",
}

func gitUnsafeArg(sub, arg string) bool {
	if long, ok := strings.CutPrefix(arg, "--"); ok {
		name, _, _ := strings.Cut(long, "=")
		return name != "" && name != "text" && slices.ContainsFunc(slices.Concat(gitUnsafeLong, gitUnsafeLongOf[sub]), func(f string) bool {
			return strings.HasPrefix(f, "--"+name)
		})
	}
	if strings.HasPrefix(arg, "-O") {
		return true
	}
	letters := gitUnsafeShort[sub]
	return letters != "" && strings.HasPrefix(arg, "-") && strings.ContainsAny(arg, letters)
}

func literalPrefix(parsed *syntax.Regexp) (prefix string, complete bool) {
	subs := []*syntax.Regexp{parsed}
	if parsed.Op == syntax.OpConcat {
		subs = parsed.Sub
	}
	var sb strings.Builder
	for _, sub := range subs {
		switch {
		case sub.Op == syntax.OpBeginText || sub.Op == syntax.OpEndText ||
			sub.Op == syntax.OpEmptyMatch || sub.Op == syntax.OpWordBoundary:
		case sub.Op == syntax.OpLiteral && sub.Flags&syntax.FoldCase == 0:
			sb.WriteString(string(sub.Rune))
		default:
			return sb.String(), false
		}
	}
	return sb.String(), true
}

const maxWildcards = 2

func isLoose(re *syntax.Regexp) bool {
	wildcards := 0
	var walk func(*syntax.Regexp) bool
	walk = func(re *syntax.Regexp) bool {
		switch re.Op {
		case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
			return true
		case syntax.OpAnyChar, syntax.OpAnyCharNotNL, syntax.OpCharClass:
			wildcards++
		}
		for _, sub := range re.Sub {
			if walk(sub) {
				return true
			}
		}
		return false
	}
	return walk(re) || wildcards > maxWildcards
}

func unquotedBracket(s string) int { return unquotedAny(s, "{[") }

func unquotedExpansion(s string) int { return unquotedAny(s, "{[*?") }

func unquotedAny(s, chars string) int {
	var quote rune
	escaped := false
	escape := escapeChar()
	for i, r := range s {
		switch {
		case escaped:
			escaped = false
		case quote != 0 && r == quote:
			quote = 0
		case r == escape && quote != '\'':
			escaped = true
		case quote != 0:
		case r == '\'' || r == '"':
			quote = r
		case strings.ContainsRune(chars, r):
			return i
		}
	}
	return -1
}

var shellName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func hidesAssignment(text string) bool {
	eq := strings.Index(text, "=")
	if eq < 0 {
		return false
	}
	i := unquotedBracket(text[:eq])
	return i > 0 && text[i] == '[' && shellName.MatchString(text[:i])
}
