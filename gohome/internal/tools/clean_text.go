package tools

import (
	"strings"
	"unicode/utf8"
)

// cleanText removes ANSI/ESC sequences, C0 controls except \n and \t,
// '\r', DEL, C1 controls (U+0080-U+009F), bidi controls and invalid UTF-8.
func cleanText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			i++
		case r == 0x1b:
			i = skipEscape(s, i+1)
		case r == 0x9b: // C1 CSI: drop its body like the ESC [ form
			i = skipCSI(s, i+size)
		case r == '\n' || r == '\t':
			b.WriteRune(r)
			i += size
		case r < 0x20 || (r >= 0x7f && r <= 0x9f) || IsBidiControl(r):
			i += size
		default:
			b.WriteString(s[i : i+size])
			i += size
		}
	}
	return b.String()
}

// skipEscape returns the index after the escape sequence whose ESC byte was
// just before i.
func skipEscape(s string, i int) int {
	// Only a printable ASCII byte after ESC makes a sequence. Otherwise the
	// ESC is dropped alone, so the next byte (a newline or the start of a
	// multi-byte character) stays.
	if i >= len(s) || s[i] < 0x20 || s[i] > 0x7e {
		return i
	}
	switch s[i] {
	case '[':
		return skipCSI(s, i+1)
	case ']', 'P', 'X', '^', '_': // OSC, DCS, SOS, PM, APC: end at BEL or ST
		for i++; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return i
	default:
		return i + 1
	}
}

// skipCSI returns the index after a CSI sequence whose parameters start at i:
// parameter and intermediate bytes (0x20-0x3F) up to a final byte 0x40-0x7E.
// Any other byte ends a malformed sequence without being consumed, so it
// never eats a newline or part of a multi-byte character.
func skipCSI(s string, i int) int {
	for ; i < len(s); i++ {
		switch {
		case s[i] >= 0x40 && s[i] <= 0x7e:
			return i + 1
		case s[i] >= 0x20 && s[i] <= 0x3f:
		default:
			return i
		}
	}
	return i
}

// IsBidiControl reports whether r is a bidi control: U+061C, U+200E, U+200F,
// U+202A-U+202E or U+2066-U+2069. Bidi controls can reorder text on screen so
// that it reads differently from what it is ("Trojan Source"). The TUI
// sanitizer and the guard use the same check.
func IsBidiControl(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
