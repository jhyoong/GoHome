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
	hexMask         = `[0-9A-Fa-f]+(,[0-9A-Fa-f]+)*`
	plainArg        = `["']?(\$|\+?\.?[0-9])[^\s;&|]*`
	redirectArg     = `[0-9]*[<>][^\s;&|]*`
	pathOrBackslash = `(\\|[^\s;&|(){}=` + "`" + `]*/)?`
)

type wrapperGroup struct {
	names      string
	flags      string
	valueFlags string
	firstArg   string
}

var wrapperGroups = []wrapperGroup{
	{names: "command", flags: "-p|--"},
	{names: "eval nohup setsid busybox nice chrt sudo", flags: anyFlag},
	{names: "taskset", flags: anyFlag, firstArg: hexMask},
	{names: "env xargs exec doas", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[aCdEIJLPSuU]|--(arg-file|argv0|chdir|delimiter|process-slot-var|split-string|unset)`},
	{names: "timeout time stdbuf ionice", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[cefios]|--(class|error|format|input|output|signal)`},
	{names: "strace", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[abeEIoOpPsSuUX]|--(attach|columns|detach-on|env|output|string-limit|summary-columns|summary-sort-by|summary-syscall-overhead|trace|trace-path|user)`},
	{names: "unshare", flags: anyFlag,
		valueFlags: `-[^\s;&|]*[GlRSw]|--(boottime|load-interp|map-group|map-groups|map-user|map-users|monotonic|propagation|root|setgid|setgroups|setuid|wd)`},
}

var wrappers = wrapperNames()

func wrapperNames() map[string]struct{} {
	var names []string
	for _, g := range wrapperGroups {
		names = append(names, g.names)
	}
	return wordSet(strings.Join(names, " "))
}

func (g wrapperGroup) pattern(space, args string) string {
	first := ""
	if g.firstArg != "" {
		first = "((" + space + "(" + g.flags + "))*" + space + g.firstArg + ")?"
	}
	return "(" + strings.Join(strings.Fields(g.names), "|") + ")" + first + "(" + space + "(" + args + "))*"
}

func denylistWrapperPattern() string {
	var calls []string
	for _, g := range wrapperGroups {
		args := g.flags + "|" + redirectArg
		if g.flags == anyFlag {
			args = anyFlag + "( " + flagValue + ")?|" + assignmentArg + "|" + plainArg + "|" + redirectArg
		}
		calls = append(calls, g.pattern(" ", args))
	}
	return pathOrBackslash + "(" + strings.Join(calls, "|") + ")"
}

func sudoCheckWrapperPattern() string {
	const maskedArg = `x+`
	var calls []string
	for _, g := range wrapperGroups {
		args := []string{g.flags, sudoAssignment, plainArg, maskedArg}
		if g.valueFlags != "" {
			args = append(args, "("+g.valueFlags+`)\s+`+flagValue)
		}
		calls = append(calls, g.pattern(`\s+`, strings.Join(args, "|")))
	}
	return pathOrBackslash + "(" + strings.Join(calls, "|") + ")"
}

func keywordPattern() string {
	return strings.Join(sortedKeys(keywords), "|")
}

var numberOrVariable = regexp.MustCompile(`^(\$.*|\+?(0x[0-9A-Fa-f]+|[0-9]*\.?[0-9]+([,-][0-9]+)*)[smhd]?)$`)

var hexMaskWord = regexp.MustCompile("^" + hexMask + "$")
