package headless

import (
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type terminalWriter struct{ w io.Writer }

func TerminalWriter(w io.Writer) io.Writer { return terminalWriter{w} }

func (t terminalWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(t.w, escapeControls(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

func escapeControls(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) && !tools.IsBidiControl(r) {
			b.WriteRune(r)
			continue
		}
		q := strconv.QuoteRune(r)
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}
