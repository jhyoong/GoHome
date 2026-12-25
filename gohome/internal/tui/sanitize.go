package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func sanitizeText(s string) string {
	clean, _ := sanitize(s, true, false)
	return clean
}

func sanitizeEditorText(s string) string {
	clean, _ := sanitize(s, true, true)
	return clean
}

func showControls(s string) (out string, found bool) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
			found = true
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
			fmt.Fprintf(&b, "\\x%02x", r)
			found = true
		case tools.IsBidiControl(r):
			fmt.Fprintf(&b, "\\u%04x", r)
			found = true
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String(), found
}

func sanitizeStream(s string) (clean, rest string) {
	return sanitize(s, false, false)
}

func sanitize(s string, final, escAlone bool) (clean, rest string) {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			if !final && !utf8.FullRuneInString(s[i:]) {
				return b.String(), s[i:]
			}
			i++
		case r == '\n' || r == '\t':
			b.WriteRune(r)
			i += size
		case r == 0x1b || (r >= 0x80 && r <= 0x9f):
			n, ok := escapeLen(s[i:], escAlone)
			if !ok {
				if final {
					return b.String(), ""
				}
				return b.String(), s[i:]
			}
			i += n
		case r < 0x20 || r == 0x7f || tools.IsBidiControl(r):
			i += size
		default:
			b.WriteString(s[i : i+size])
			i += size
		}
	}
	return b.String(), ""
}

func escapeLen(s string, escAlone bool) (n int, ok bool) {
	if s[0] == 0x1b {
		if len(s) < 2 {
			return 0, false
		}
		c := s[1]
		switch {
		case c == '[':
			return csiLen(s, 2)
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
			return stringSeqLen(s, 2)
		case escAlone:
			return 1, true
		case c >= 0x20 && c <= 0x2f:
			j := 2
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j == len(s) {
				return 0, false
			}
			if s[j] >= 0x30 && s[j] <= 0x7e {
				return j + 1, true
			}
			return 1, true
		case c >= 0x30 && c <= 0x7e:
			return 2, true
		default:
			return 1, true
		}
	}
	r, size := utf8.DecodeRuneInString(s)
	switch r {
	case 0x9b:
		return csiLen(s, size)
	case 0x90, 0x98, 0x9d, 0x9e, 0x9f:
		return stringSeqLen(s, size)
	}
	return size, true
}

func csiLen(s string, start int) (int, bool) {
	for j := start; j < len(s); j++ {
		c := s[j]
		switch {
		case c >= 0x40 && c <= 0x7e:
			return j + 1, true
		case c >= 0x20 && c <= 0x3f:
		default:
			return j, true
		}
	}
	return 0, false
}

func stringSeqLen(s string, start int) (int, bool) {
	for j := start; j < len(s); j++ {
		switch s[j] {
		case 0x07:
			return j + 1, true
		case 0x1b:
			if j+1 == len(s) {
				return 0, false
			}
			if s[j+1] == '\\' {
				return j + 2, true
			}
			return j, true
		case 0xc2:
			if j+1 == len(s) {
				return 0, false
			}
			if s[j+1] == 0x9c {
				return j + 2, true
			}
		}
	}
	return 0, false
}
