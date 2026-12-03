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

// ValidatePattern checks a shell whitelist pattern. It returns an error for a
// pattern that is invalid or would let an interpreter run any code, and a
// warning for an allowed pattern that still lets an interpreter run code from
// its arguments.
func ValidatePattern(pat string) (warning string, err error) {
	re, err := compileShellPattern(pat)
	if err != nil {
		return "", err
	}
	for _, name := range sortedKeys(interpreters) {
		if matchesWholeWord(re, name) {
			return "", fmt.Errorf("%q would let %s run any code", pat, name)
		}
		for _, f := range codeFlags {
			if matchesWholeWord(re, name+" "+f+" x") {
				return "", fmt.Errorf("%q would let %s run any code", pat, name)
			}
		}
	}
	for _, name := range sortedKeys(interpreters) {
		if matchesWholeWord(re, name+" x") {
			return runsCodeWarning(name), nil
		}
	}
	prefix, _ := re.LiteralPrefix()
	if fields := strings.Fields(prefix); len(fields) > 0 {
		if _, ok := interpreters[fields[0]]; ok {
			return runsCodeWarning(fields[0]), nil
		}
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

var findUnsafe = wordSet("-exec -execdir -ok -okdir -delete -fprint -fprint0 -fprintf")

// hasUnsafeForm reports whether a command that matched the whitelist uses a
// form that runs other commands or writes files: find with an action flag, or
// git with -c or --config-env before the subcommand.
func hasUnsafeForm(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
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
