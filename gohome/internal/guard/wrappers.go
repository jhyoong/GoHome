package guard

import (
	"regexp"
	"strings"
)

var keywords = wordSet("do then else elif if while until !")

const (
	anyFlag           = `-[^\s;&|]+`
	flagValue         = ` [^\s;&|-][^\s;&|]*`
	assignmentArg     = `[A-Za-z_][A-Za-z0-9_]*=[^\s;&|]*`
	numericWrapperArg = `\+?(0x[0-9A-Fa-f]+|[0-9]*\.?[0-9]+([,-][0-9]+)*)[smhd]?`
	pathOrBackslash   = `(\\|[^\s;&|(){}=` + "`" + `]*/)?`
)

type wrapperGroup struct {
	names      string
	flags      string
	valueFlags string
}

var wrapperGroups = []wrapperGroup{
	{names: "command", flags: "-p"},
	{names: "eval nohup setsid busybox nice chrt taskset", flags: anyFlag},
	{names: "env xargs exec doas", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[aCdEIJLPSuU]|--(arg-file|argv0|chdir|delimiter|process-slot-var|split-string|unset)`},
	{names: "timeout time stdbuf ionice", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[cefios]|--(class|error|format|input|output|signal)`},
	{names: "sudo", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[acCDghpRrtTuU]|--(chdir|chroot|group|host|other-user|prompt|role|type|user)`},
}

var wrappers = wrapperNames()

func wrapperNames() map[string]struct{} {
	var names []string
	for _, g := range wrapperGroups {
		names = append(names, g.names)
	}
	return wordSet(strings.Join(names, " "))
}

func (g wrapperGroup) pattern() string {
	args := g.flags + "|" + assignmentArg + "|" + numericWrapperArg
	if g.valueFlags != "" {
		args += "|(" + g.valueFlags + ")" + flagValue
	}
	return "(" + strings.Join(strings.Fields(g.names), "|") + ")( (" + args + "))*"
}

func wrapperPattern() string {
	var calls []string
	for _, g := range wrapperGroups {
		calls = append(calls, g.pattern())
	}
	return pathOrBackslash + "(" + strings.Join(calls, "|") + ")"
}

func keywordPattern() string {
	return strings.Join(sortedKeys(keywords), "|")
}

var numericWrapperArgRe = regexp.MustCompile("^" + numericWrapperArg + "$")
