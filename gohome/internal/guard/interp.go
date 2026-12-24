package guard

import (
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

// interpreters are programs that run arbitrary code from their arguments
// (names are lower case: normWord lowers the command word). A
// whitelist rule must not let them run any code.
var interpreters = wordSet("bash sh zsh dash ksh fish pwsh powershell cmd python python3 node deno bun perl ruby php lua awk gawk mawk osascript rscript julia tclsh wish env xargs nice nohup timeout exec eval command busybox")

// destructive are programs that delete, overwrite or kill.
var destructive = wordSet("rm rmdir mv dd chmod chown kill pkill killall shred truncate mkfs")

// codeFlags are the flags that make an interpreter run code given inline.
var codeFlags = []string{"-c", "-e", "-E", "-r", "-p", "--eval", "--command", "-Command", "-command", "-EncodedCommand", "-encodedcommand"}

// wrappers run another command given in their arguments.
var wrappers = wordSet("env xargs nice nohup timeout exec eval command busybox time stdbuf ionice setsid chrt taskset doas sudo")

// stripQuotes removes the quote and backslash characters the shell would strip.
func stripQuotes(s string) string {
	return strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(s)
}

// normWord reduces a command word to the program name: quotes and escapes
// removed, path base name, lower case, no ".exe" and no version suffix.
// It returns the bare name and the name without a version suffix.
func normWord(w string) (name, unversioned string) {
	w = stripQuotes(w)
	if i := strings.LastIndex(w, "/"); i >= 0 {
		w = w[i+1:]
	}
	w = strings.TrimSuffix(strings.ToLower(w), ".exe")
	return w, strings.TrimRight(w, "0123456789.")
}

// variants returns the spellings of an interpreter name that hide it from a
// plain match.
func variants(name string) []string {
	return []string{name, `\` + name, "/bin/" + name, "/usr/bin/" + name,
		strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:], name + ".exe"}
}

// ValidatePattern checks a shell whitelist pattern. It returns an error for a
// pattern that is invalid or would let an interpreter run any code, and a
// warning for an allowed pattern that still lets an interpreter or wrapper run
// code from its arguments.
//
// Beyond a few direct probes, the decision uses the literal prefix of the
// pattern: the command word, and for an interpreter or wrapper the words that
// follow it. A rule that leaves the command or its first real argument open
// (a regex part) is refused.
func ValidatePattern(pat string) (warning string, err error) {
	re, err := compileShellPattern(pat)
	if err != nil {
		return "", err
	}
	refuse := func(name string) (string, error) {
		return "", fmt.Errorf("%q would let %s run any code", pat, name)
	}
	for _, name := range sortedKeys(interpreters) {
		for _, w := range variants(name) {
			if matchesWholeWord(re, w) {
				return refuse(name)
			}
			for _, f := range codeFlags {
				if matchesWholeWord(re, w+" "+f+" x") {
					return refuse(name)
				}
			}
		}
	}

	norm, _ := NormalizePattern(pat)
	parsed, perr := syntax.Parse(norm, syntax.Perl)
	if perr != nil {
		return "", perr
	}
	// A regex part can hide a NAME=value word from the literal prefix: in
	// "^FOO+=1 bash" the + is a repeat. So when the pattern read as plain text
	// starts with an assignment, that reading must pass the check too.
	text := strings.ReplaceAll(strings.TrimPrefix(norm, "^"), `\`, "")
	if hidesAssignment(text) {
		return "", fmt.Errorf("%q would let any command run any code", pat)
	}
	raw, _ := splitWords(text)
	if len(raw) > 0 && isAssignment(raw[0]) {
		if _, err := (literalWords{words: raw, lastComplete: true}).check(0, pat); err != nil {
			return "", err
		}
	}
	// The pattern is anchored as a whole, so each top-level alternative is a
	// separate rule.
	branches := []*syntax.Regexp{parsed}
	if parsed.Op == syntax.OpAlternate {
		branches = parsed.Sub
	}
	for _, raw := range branches {
		br := raw.Simplify()
		prefix, complete := literalPrefix(br)
		words, open := splitWords(prefix)
		lw := literalWords{
			words:        words,
			lastComplete: !open && (complete || strings.HasSuffix(prefix, " ") || strings.HasSuffix(prefix, "\t")),
			loose:        isLoose(raw) || isLoose(br),
		}
		w, err := lw.check(0, pat)
		if err != nil {
			return "", err
		}
		if warning == "" {
			warning = w
		}
	}
	return warning, nil
}

// literalWords is the literal prefix of a pattern split into words.
type literalWords struct {
	words        []string
	lastComplete bool
	loose        bool // the pattern can match more than a fixed, nearly literal text
}

func (lw literalWords) isComplete(i int) bool {
	return i < len(lw.words)-1 || (i == len(lw.words)-1 && lw.lastComplete)
}

var numberOrDuration = regexp.MustCompile(`^[+]?[0-9]+(\.[0-9]+)?[smhd]?$`)

var assignmentWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[[^\]]*\])?\+?=`)

// isAssignment reports whether w (quotes removed) is a NAME=value word (also
// NAME+=value, NAME[i]=value or NAME[i]+=value, as bash allows) that
// sets an environment variable for the command after it.
func isAssignment(w string) bool {
	return assignmentWord.MatchString(w)
}

// isWrapperArg reports whether w, after a wrapper, is a flag, a NAME=value
// word or a number, and so not the wrapped command.
func isWrapperArg(w string) bool {
	return strings.HasPrefix(w, "-") || strings.Contains(w, "=") || numberOrDuration.MatchString(w)
}

// envBoolFlags are env flags that take no value.
var envBoolFlags = wordSet("-i -0 --ignore-environment --null")

// isFlagValue reports whether words[j] may be the value of the flag before
// it, for the wrapper cmd at words[i].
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

// splitWords splits s into words the way the shell would: blanks outside
// quotes separate words, and quote characters and escaping backslashes are
// removed ($'...' and $"..." count as quotes). open reports whether s ends
// inside a quote or after a backslash.
func splitWords(s string) (words []string, open bool) {
	var sb strings.Builder
	inWord := false
	var quote rune
	escaped := false
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '$' && quote == 0 && !escaped && i+1 < len(rs) && (rs[i+1] == '\'' || rs[i+1] == '"'):
			// $'...' and $"..." are quotes too; drop the $.
			inWord = true
		case escaped:
			sb.WriteRune(r)
			escaped = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' {
				escaped = true
			} else {
				sb.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == '\\':
			escaped = true
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, sb.String())
				sb.Reset()
				inWord = false
			}
		default:
			sb.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, sb.String())
	}
	return words, quote != 0 || escaped
}

// check applies the structural rule to the command word at index i.
func (lw literalWords) check(i int, pat string) (string, error) {
	refuse := func(name string) (string, error) {
		return "", fmt.Errorf("%q would let %s run any code", pat, name)
	}
	if i >= len(lw.words) {
		return refuse("any command")
	}
	if isAssignment(lw.words[i]) {
		// Leading NAME=value words work like env: the next word is the
		// command.
		j := i
		for ; j < len(lw.words) && isAssignment(lw.words[j]); j++ {
			if !lw.isComplete(j) {
				return refuse("any command")
			}
		}
		if j < len(lw.words) && !lw.isComplete(j) && lw.loose {
			return refuse("any command")
		}
		return lw.check(j, pat)
	}
	word := lw.words[i]
	name, base := normWord(word)
	kind, cmd := commandKind(name, base)
	if !lw.isComplete(i) {
		// The command word is only partly known.
		if kind != "" {
			return refuse(cmd)
		}
		var matches []string
		for _, set := range []map[string]struct{}{interpreters, wrappers} {
			for k := range set {
				if strings.HasPrefix(k, name) {
					matches = append(matches, k)
				}
			}
		}
		if len(matches) > 0 {
			// Name every match, sorted, so the text is the same on every run.
			slices.Sort(matches)
			return refuse(strings.Join(slices.Compact(matches), ", "))
		}
		return "", nil
	}
	switch kind {
	case "interpreter":
		for j := i + 1; j < len(lw.words); j++ {
			w := lw.words[j]
			isFlag := strings.HasPrefix(w, "-") ||
				(strings.HasPrefix(w, "/") && (cmd == "cmd" || cmd == "pwsh" || cmd == "powershell"))
			if !isFlag {
				// A partly known word names a script only if the rest of the
				// pattern is not loose. After python -m it must name the module.
				if !lw.isComplete(j) && (lw.loose || lw.words[j-1] == "-m") {
					return refuse(cmd)
				}
				return runsCodeWarning(cmd), nil
			}
			if w == "-m" && (cmd == "python" || cmd == "python3") {
				continue
			}
			return refuse(cmd)
		}
		return refuse(cmd)
	case "wrapper":
		if cmd == "eval" {
			return refuse(cmd)
		}
		for j := i + 1; j < len(lw.words); j++ {
			w := lw.words[j]
			if isWrapperArg(w) {
				continue
			}
			if isFlagValue(lw.words, i, j, cmd) {
				// The word may also be the wrapped command, so it must pass
				// as one.
				if _, err := lw.check(j, pat); err != nil {
					return "", err
				}
				continue
			}
			if !lw.isComplete(j) && lw.loose {
				return refuse(cmd)
			}
			if _, err := lw.check(j, pat); err != nil {
				return "", err
			}
			return runsCodeWarning(cmd), nil
		}
		return refuse(cmd)
	}
	return "", nil
}

// commandKind classifies a normalized command word as a wrapper or an
// interpreter, and returns the name it matched.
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

func sortedKeys(m map[string]struct{}) []string {
	return slices.Sorted(maps.Keys(m))
}

var findUnsafe = wordSet("-fls -exec -execdir -ok -okdir -delete -fprint -fprint0 -fprintf")

// hasUnsafeForm reports whether a command that matched the whitelist uses a
// form that runs other commands or writes files: find with an action flag, or
// git with -c, --config-env or --exec-path before the subcommand, or --output
// after it. The check applies to every word that may be the command: the
// first word after leading NAME=value words and after wrappers with their
// flags and values.
func hasUnsafeForm(cmd string) bool {
	words, open := splitWords(cmd)
	if open {
		return true // an unbalanced quote leaves the words unknown
	}
	for _, i := range commandStarts(words) {
		if unsafeAt(words, i) {
			return true
		}
	}
	return false
}

// commandStarts returns the indexes of words that may be the command word:
// leading NAME=value words are skipped, and for a wrapper the wrapped command
// is followed. A word that may be either a flag value or the wrapped command
// counts as both.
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
			if isWrapperArg(words[j]) {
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

// unsafeAt reports whether the command starting at words[i] is a find with an
// action flag, or a git with a flag that sets config, writes a file or runs a
// program: -c, --config-env, --exec-path, -p or --paginate before the
// subcommand, or one that gitUnsafeArg refuses after it.
func unsafeAt(words []string, i int) bool {
	name, _ := normWord(words[i])
	switch name {
	case "find":
		for _, f := range words[i+1:] {
			if _, bad := findUnsafe[f]; bad {
				return true
			}
		}
	case "git":
		for k := i + 1; k < len(words); k++ {
			f := words[k]
			if !strings.HasPrefix(f, "-") {
				// The subcommand.
				for _, w := range words[k+1:] {
					if gitUnsafeArg(f, w) {
						return true
					}
				}
				break
			}
			if f == "-p" || f == "--paginate" { // runs the pager program
				return true
			}
			if f == "-c" || f == "--config-env" || strings.HasPrefix(f, "--config-env=") ||
				f == "--exec-path" || strings.HasPrefix(f, "--exec-path=") {
				return true
			}
			switch f {
			case "-C", "--git-dir", "--work-tree", "--namespace":
				k++ // these take a separate argument
			}
		}
	}
	return false
}

// gitUnsafeLong are the long git flags that write a file or run a program.
var gitUnsafeLong = []string{
	"--output", "--output-directory", "--exec", "--upload-pack", "--receive-pack",
	"--ext-diff", "--textconv", "--open-files-in-pager",
}

// gitUnsafeShort are the short flags that do so, by subcommand. They can be
// joined with others ("-ko"). In other subcommands the same letter is harmless.
var gitUnsafeShort = map[string]string{
	"format-patch": "o", // --output-directory
	"archive":      "o", // --output
	"clone":        "u", // --upload-pack
	"rebase":       "x", // --exec
	"grep":         "O", // --open-files-in-pager
}

// gitUnsafeArg reports whether arg, a word after the git subcommand sub, is a
// flag that writes a file or runs a program. Git accepts a shortened long
// flag, so a prefix of one counts too, except --text, a flag of its own.
func gitUnsafeArg(sub, arg string) bool {
	if long, ok := strings.CutPrefix(arg, "--"); ok {
		name, _, _ := strings.Cut(long, "=")
		return name != "" && name != "text" && slices.ContainsFunc(gitUnsafeLong, func(f string) bool {
			return strings.HasPrefix(f, "--"+name)
		})
	}
	if strings.HasPrefix(arg, "-O") { // an order file, or the pager of grep
		return true
	}
	letters := gitUnsafeShort[sub]
	return letters != "" && strings.HasPrefix(arg, "-") && strings.ContainsAny(arg, letters)
}

// literalPrefix returns the literal text the pattern starts with and whether
// the whole pattern is that literal. Case-insensitive parts, groups and
// alternations end the prefix.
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

// maxWildcards is how many single-character wildcards (., \S, [a-z] and
// the like) may follow a partly known script or command word.
const maxWildcards = 2

// isLoose reports whether re has any repeat (*, +, ?, {n,m}) or more than
// maxWildcards single-character wildcards, counted across all alternatives.
// Such a pattern can stretch a partly known script name into another path.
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

// unquotedBracket returns the index of the first { or [ in s that is outside
// quotes and not escaped, or -1. Bash expands such characters (braces, globs,
// array subscripts), which can hide flags or assignments from the checks.
func unquotedBracket(s string) int { return unquotedAny(s, "{[") }

// unquotedExpansion is like unquotedBracket but also finds * and ?. Bash
// expands an unquoted glob such as "-del*" or "-delet?" into a flag the
// checks never see.
func unquotedExpansion(s string) int { return unquotedAny(s, "{[*?") }

// unquotedAny returns the index of the first byte of chars in s that is
// outside quotes and not escaped, or -1.
func unquotedAny(s, chars string) int {
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case quote == '"':
			switch c {
			case '\\':
				escaped = true
			case '"':
				quote = 0
			}
		case c == '\\':
			escaped = true
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte(chars, c) >= 0:
			return i
		}
	}
	return -1
}

var shellName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// hidesAssignment reports whether the plain text of a pattern starts with
// NAME[ ... before its first "=": bash allows blanks inside the subscript, so
// the word split would miss the assignment.
func hidesAssignment(text string) bool {
	eq := strings.Index(text, "=")
	if eq < 0 {
		return false
	}
	i := unquotedBracket(text[:eq])
	return i > 0 && text[i] == '[' && shellName.MatchString(text[:i])
}
