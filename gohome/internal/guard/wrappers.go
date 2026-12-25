package guard

import (
	"regexp"
	"strings"
)

var keywords = wordSet("do then else elif if while until !")

const (
	anyFlag         = `-[^\s;&|]+`
	flagValue       = `[^\s;&|-][^\s;&|]*`
	assignmentArg   = `[A-Za-z_][A-Za-z0-9_]*=[^\s;&|]*`
	sudoAssignment  = `[A-Za-z_][A-Za-z0-9_]*=\S*`
	plainArg        = `["']?(\$|\+?\.?[0-9])[^\s;&|]*`
	pathOrBackslash = `(\\|[^\s;&|(){}=` + "`" + `]*/)?`
)

type wrapperGroup struct {
	names      string
	flags      string
	valueFlags string
}

var wrapperGroups = []wrapperGroup{
	{names: "command", flags: "-p|--"},
	{names: "eval nohup setsid busybox nice chrt taskset sudo", flags: anyFlag},
	{names: "env xargs exec doas", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[aCdEIJLPSuU]|--(arg-file|argv0|chdir|delimiter|process-slot-var|split-string|unset)`},
	{names: "timeout time stdbuf ionice", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[cefios]|--(class|error|format|input|output|signal)`},
}

var wrappers = wrapperNames()

func wrapperNames() map[string]struct{} {
	var names []string
	for _, g := range wrapperGroups {
		names = append(names, g.names)
	}
	return wordSet(strings.Join(names, " "))
}

func denylistWrapperPattern() string {
	return pathOrBackslash + "(" + strings.Join(sortedKeys(wrappers), "|") + ")" +
		"( (" + anyFlag + "( " + flagValue + ")?|" + assignmentArg + "|" + plainArg + "))*"
}

func sudoCheckWrapperPattern() string {
	const maskedArg = `x+`
	var calls []string
	for _, g := range wrapperGroups {
		args := []string{g.flags, sudoAssignment, plainArg, maskedArg}
		if g.valueFlags != "" {
			args = append(args, "("+g.valueFlags+`)\s+`+flagValue)
		}
		calls = append(calls, "("+strings.Join(strings.Fields(g.names), "|")+`)(\s+(`+strings.Join(args, "|")+"))*")
	}
	return pathOrBackslash + "(" + strings.Join(calls, "|") + ")"
}

func keywordPattern() string {
	return strings.Join(sortedKeys(keywords), "|")
}

var numberOrVariable = regexp.MustCompile(`^(\$.*|\+?(0x[0-9A-Fa-f]+|[0-9]*\.?[0-9]+([,-][0-9]+)*)[smhd]?)$`)
