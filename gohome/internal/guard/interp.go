package guard

import (
	"fmt"
	"sort"
	"strings"
)

func wordSet(words string) map[string]struct{} {
	m := make(map[string]struct{})
	for _, w := range strings.Fields(words) {
		m[w] = struct{}{}
	}
	return m
}

// interpreters are programs that run arbitrary code from their arguments. A
// whitelist rule must not let them run any code.
var interpreters = wordSet("bash sh zsh dash ksh fish pwsh powershell cmd python python3 node deno bun perl ruby php lua awk gawk mawk env xargs nice nohup timeout exec eval command busybox")

// destructive are programs that delete, overwrite or kill.
var destructive = wordSet("rm rmdir mv dd chmod chown kill pkill killall shred truncate mkfs")

// codeFlags are the flags that make an interpreter run code given inline.
var codeFlags = []string{"-c", "-e", "-E", "-r", "-p", "--eval", "--command", "-Command", "-command", "-EncodedCommand", "-encodedcommand"}

// flagProbes are argument lists that end in running code, including combined
// short flags and flags placed before the code flag.
var flagProbes = []string{"-lc x", "-ec x", "-xc x", "-l -c x", "--login -c x", "-x -c x", "-u -c x", "-i -c x"}

// wrappers run another command given in their arguments.
var wrappers = wordSet("env xargs nice nohup timeout exec eval command busybox")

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

func interpreterName(w string) (string, bool) {
	name, base := normWord(w)
	if _, ok := interpreters[name]; ok {
		return name, true
	}
	if _, ok := interpreters[base]; ok {
		return base, true
	}
	return "", false
}

// variants returns the spellings of an interpreter name that hide it from a
// plain match.
func variants(name string) []string {
	return []string{name, `\` + name, "/bin/" + name, "/usr/bin/" + name,
		strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:], name + ".exe"}
}

// ValidatePattern checks a shell whitelist pattern. It returns an error for a
// pattern that is invalid or would let an interpreter run any code, and a
// warning for an allowed pattern that still lets an interpreter run code from
// its arguments.
func ValidatePattern(pat string) (warning string, err error) {
	re, err := compileShellPattern(pat)
	if err != nil {
		return "", err
	}
	refuse := func(name string) (string, error) {
		return "", fmt.Errorf("%q would let %s run any code", pat, name)
	}
	prefix, _ := re.LiteralPrefix()
	fields := strings.Fields(prefix)
	first := ""
	if len(fields) > 0 {
		first = fields[0]
	}
	firstInterp, firstIsInterp := interpreterName(first)

	// A pattern whose literal prefix is just an interpreter name is open-ended
	// (for example "^python3.12" or "^bash\\.exe").
	if firstIsInterp && len(fields) == 1 && !strings.HasSuffix(prefix, " ") && !strings.HasSuffix(prefix, "\t") {
		return refuse(firstInterp)
	}

	words := map[string][]string{}
	for _, name := range sortedKeys(interpreters) {
		words[name] = variants(name)
	}
	if firstIsInterp {
		words[firstInterp] = append(words[firstInterp], first)
	}
	for _, name := range sortedKeys(interpreters) {
		for _, w := range words[name] {
			if matchesWholeWord(re, w) {
				return refuse(name)
			}
			for _, f := range codeFlags {
				if matchesWholeWord(re, w+" "+f+" x") {
					return refuse(name)
				}
			}
			for _, f := range flagProbes {
				if matchesWholeWord(re, w+" "+f) {
					return refuse(name)
				}
			}
		}
	}

	// A wrapper prefix lets any command run behind it. The rule is open-ended
	// when it matches a shorter wrapper prefix plus "bash -c x", or when its
	// last literal word is only a wrapper argument (a flag, number or NAME=value).
	if _, ok := wrappers[firstInterp]; firstIsInterp && ok {
		for k := 1; k <= len(fields); k++ {
			if k == len(fields) && !isWrapperArg(fields[k-1]) {
				break
			}
			if matchesWholeWord(re, strings.Join(fields[:k], " ")+" bash -c x") {
				return refuse(firstInterp)
			}
		}
	}

	for _, name := range sortedKeys(interpreters) {
		if matchesWholeWord(re, name+" x") {
			return runsCodeWarning(name), nil
		}
	}
	if firstIsInterp {
		return runsCodeWarning(firstInterp), nil
	}
	return "", nil
}

func runsCodeWarning(name string) string {
	return "this rule lets " + name + " run code from its arguments"
}

func sortedKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var findUnsafe = wordSet("-fls -exec -execdir -ok -okdir -delete -fprint -fprint0 -fprintf")

// hasUnsafeForm reports whether a command that matched the whitelist uses a
// form that runs other commands or writes files: find with an action flag, or
// git with -c or --config-env before the subcommand.
func hasUnsafeForm(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	for i := range fields {
		fields[i] = stripQuotes(fields[i])
	}
	cmdName, _ := normWord(fields[0])
	switch cmdName {
	case "find":
		for _, f := range fields[1:] {
			if _, bad := findUnsafe[f]; bad {
				return true
			}
		}
	case "git":
		for i := 1; i < len(fields); i++ {
			f := fields[i]
			if !strings.HasPrefix(f, "-") {
				break
			}
			if f == "-c" || f == "--config-env" || strings.HasPrefix(f, "--config-env=") {
				return true
			}
			switch f {
			case "-C", "--git-dir", "--work-tree", "--namespace":
				i++ // these take a separate argument
			}
		}
	}
	return false
}

// isWrapperArg reports whether w looks like an argument of a wrapper command
// (a flag, a number or duration, or NAME=value) rather than the wrapped command.
func isWrapperArg(w string) bool {
	if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
		return true
	}
	return w != "" && strings.Trim(w, "0123456789.smhd") == "" && strings.ContainsAny(w[:1], "0123456789")
}
