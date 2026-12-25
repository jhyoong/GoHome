package guard

import (
	"regexp"
	"runtime"
	"strings"
)

var sudoRe = regexp.MustCompile(
	`(?:^|[;&|({` + "`" + `\n])` +
		`(?:\s*(?:do|then|else|elif|if|while|until|!|time|command|exec|nice|nohup|[A-Za-z_][A-Za-z0-9_]*=\S*|env(?:\s+[A-Za-z_][A-Za-z0-9_]*=\S*)*)\s)*` +
		`\s*(?:\\|[^\s;&|(){}=` + "`" + `]*/)?sudo(?:\s|$)`)

func isSudoCommand(command string) bool {
	return sudoRe.MatchString(maskQuotes(command))
}

func maskQuotes(cmd string) string {
	var b strings.Builder
	b.Grow(len(cmd))
	for i := 0; i < len(cmd); {
		switch cmd[i] {
		case '\\':
			end := min(i+2, len(cmd))
			b.WriteString(cmd[i:end])
			i = end
		case '\'':
			ansiC := i > 0 && cmd[i-1] == '$'
			end := singleQuoteEnd(cmd, i+1, ansiC)
			writeQuoted(&b, cmd[i+1:end], strings.Repeat("x", end-i-1))
			i = end + 1
		case '"':
			end, masked := doubleQuote(cmd, i+1)
			writeQuoted(&b, cmd[i+1:end], masked)
			i = end + 1
		default:
			b.WriteByte(cmd[i])
			i++
		}
	}
	return b.String()
}

func writeQuoted(b *strings.Builder, raw, masked string) {
	if raw != "" && !strings.ContainsAny(raw, " \t\n;&|()<>{}`$\\'\"") {
		b.WriteString(raw)
		return
	}
	b.WriteString(masked)
}

func singleQuoteEnd(cmd string, start int, ansiC bool) int {
	for j := start; j < len(cmd); j++ {
		if ansiC && cmd[j] == '\\' {
			j++
			continue
		}
		if cmd[j] == '\'' {
			return j
		}
	}
	return len(cmd)
}

func doubleQuote(cmd string, start int) (end int, masked string) {
	var b strings.Builder
	for j := start; j < len(cmd); {
		switch {
		case cmd[j] == '"':
			return j, b.String()
		case cmd[j] == '\\':
			n := min(2, len(cmd)-j)
			b.WriteString(strings.Repeat("x", n))
			j += n
		case strings.HasPrefix(cmd[j:], "$("):
			e := substEnd(cmd, j+2)
			b.WriteString("$(" + maskQuotes(cmd[j+2:e]) + ")")
			j = e + 1
		case cmd[j] == '`':
			e := backtickEnd(cmd, j+1)
			b.WriteString("`" + maskQuotes(cmd[j+1:e]) + "`")
			j = e + 1
		default:
			b.WriteByte('x')
			j++
		}
	}
	return len(cmd), b.String()
}

func substEnd(cmd string, start int) int {
	depth := 1
	for j := start; j < len(cmd); j++ {
		switch cmd[j] {
		case '\\':
			j++
		case '\'':
			j = singleQuoteEnd(cmd, j+1, j > 0 && cmd[j-1] == '$')
		case '"':
			j, _ = doubleQuote(cmd, j+1)
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return len(cmd)
}

func backtickEnd(cmd string, start int) int {
	for j := start; j < len(cmd); j++ {
		if cmd[j] == '\\' {
			j++
			continue
		}
		if cmd[j] == '`' {
			return j
		}
	}
	return len(cmd)
}

var hostGOOS = runtime.GOOS

func needsSudoPassword(command string) bool {
	return hostGOOS != "windows" && isSudoCommand(command)
}
