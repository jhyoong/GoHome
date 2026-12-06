package guard

import (
	"regexp"
	"runtime"
	"strings"
)

// sudoRe matches sudo in command position: after the start of the command,
// a shell operator (;, &, |), an opening ( { or backtick, or a newline,
// optionally followed by shell keywords and prefixes that start a command
// (do, then, else, elif, if, while, until, !, time, command, exec, nice,
// nohup, VAR=value, env VAR=value). The sudo word itself may be written as
// a path (/usr/bin/sudo) or escaped (\sudo). A path holds no "=", so the
// value in SUDO=/usr/bin/sudo is not a sudo command.
var sudoRe = regexp.MustCompile(
	`(?:^|[;&|({` + "`" + `\n])` +
		`(?:\s*(?:do|then|else|elif|if|while|until|!|time|command|exec|nice|nohup|[A-Za-z_][A-Za-z0-9_]*=\S*|env(?:\s+[A-Za-z_][A-Za-z0-9_]*=\S*)*)\s)*` +
		`\s*(?:\\|[^\s;&|(){}=` + "`" + `]*/)?sudo(?:\s|$)`)

// IsSudoCommand reports whether the given shell command invokes sudo.
// It matches sudo in command position (see sudoRe) but not as a substring
// of another word, as an argument to another command, or inside quotes.
func IsSudoCommand(command string) bool {
	return sudoRe.MatchString(maskQuotes(command))
}

// maskQuotes prepares a command for sudoRe. Quoted text is data, so it is
// replaced with "x" bytes. A quoted plain word ('sudo') loses its quotes
// instead, as in the shell. Command substitutions inside double quotes run,
// so they are kept. This is a scanner, not a shell parser: here-documents
// and comments are not handled.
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

// writeQuoted writes the body of a quoted string: raw when it is a plain
// word, else masked.
func writeQuoted(b *strings.Builder, raw, masked string) {
	if raw != "" && !strings.ContainsAny(raw, " \t\n;&|()<>{}`$\\'\"") {
		b.WriteString(raw)
		return
	}
	b.WriteString(masked)
}

// singleQuoteEnd returns the index of the quote that closes a single-quoted
// string whose body starts at start, or len(cmd) when it is not closed. In
// $'...' a backslash escapes the next byte.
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

// doubleQuote scans a double-quoted string whose body starts at start. It
// returns the index of the closing quote (len(cmd) when not closed) and the
// masked body, which keeps $(...) and backtick substitutions.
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

// substEnd returns the index of the ) that closes a $( whose body starts at
// start, or len(cmd) when it is not closed. Quoted parentheses do not count.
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

// backtickEnd returns the index of the unescaped backtick that closes a
// backtick substitution whose body starts at start, or len(cmd).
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

// isSudoCommandOn is IsSudoCommand for the given GOOS. The shell tool does
// not feed the sudo password to PowerShell, so nothing counts as sudo on
// Windows and no password is asked for.
func isSudoCommandOn(goos, command string) bool {
	return goos != "windows" && IsSudoCommand(command)
}

// hostGOOS is the OS the guard decides for; tests override it.
var hostGOOS = runtime.GOOS

// needsSudoPassword reports whether command needs the sudo password prompt
// on the current OS.
func needsSudoPassword(command string) bool {
	return isSudoCommandOn(hostGOOS, command)
}
