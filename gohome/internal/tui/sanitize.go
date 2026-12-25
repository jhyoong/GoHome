package tui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func sanitizeText(s string) string {
	clean, _ := sanitize(s, true)
	return clean
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func cleanInput(before, s string) string {
	s, _ = showRunes(lineBreaks.Replace(s), func(_, r, _ rune) bool { return tools.IsBidiControl(r) && !directionMark(r) })
	return showInvisible(before, s)
}

func cleanInputLine(before, s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	return onOneLine.Replace(strings.Trim(cleanInput(before, s), "\n"))
}

func directionMark(r rune) bool { return r == 0x200e || r == 0x200f || r == 0x061c }

func onlyVisible(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || invisible(r) {
			return -1
		}
		return r
	}, sanitizeText(s))
}

func showInvisible(before, s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prev, _ := utf8.DecodeLastRuneInString(before)
	for _, r := range s {
		switch {
		case !invisible(r) || directionMark(r) || joins(prev, r):
			b.WriteRune(r)
			prev = r
			continue
		default:
			writeCode(&b, r)
		}
		prev = 'x'
	}
	return b.String()
}

func invisible(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector,
		unicode.Other_Default_Ignorable_Code_Point) && !unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

func joins(prev, r rune) bool {
	const zwnj, zwj = 0x200c, 0x200d
	visible := prev >= 0x80 && prev != utf8.RuneError && !invisible(prev)
	if r == zwnj || r == zwj {
		return visible || unicode.Is(unicode.Variation_Selector, prev)
	}
	return unicode.Is(unicode.Variation_Selector, r) && (visible || strings.ContainsRune("0123456789#*", prev))
}

func showControls(s string) (out string, found bool) { return showRunes(s, hidden) }

func hidden(prev, r, next rune) bool {
	return tools.IsBidiControl(r) || (invisible(r) && !joinsBoth(prev, r, next))
}

func promptText(s string) (out string, found bool) {
	return showRunes(s, func(prev, r, next rune) bool { return hidden(prev, r, next) || oddSpace(prev, r, next) })
}

const blanks = "\u2800\ufffc\U0001d159\U00013441\U00013442\U00016fe4"

func oddSpace(prev, r, next rune) bool {
	const wideSpace = 0x3000
	cjk := func(r rune) bool { return r == 'ー' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }
	if r == wideSpace && cjk(prev) && cjk(next) {
		return false
	}
	return strings.ContainsRune(blanks, r) || (r != ' ' && unicode.Is(unicode.Zs, r))
}

var breaksAsText = strings.NewReplacer("\n", `\n`, "\t", `\t`)

func showLine(s string) string {
	s, _ = showControls(s)
	return breaksAsText.Replace(s)
}

func promptLine(s string) string {
	s, _ = promptText(s)
	return breaksAsText.Replace(s)
}

var joiningScripts = []*unicode.RangeTable{unicode.Arabic, unicode.Syriac, unicode.Mongolian, unicode.Nko,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil,
	unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar}

const viramas = "\u094d\u09cd\u0a4d\u0acd\u0b4d\u0bcd\u0c4d\u0ccd\u0d4d\u0dca"

func joinsBoth(prev, r, next rune) bool {
	const zwnj, zwj, textStyle, emojiStyle, keycap = 0x200c, 0x200d, 0xfe0e, 0xfe0f, 0x20e3
	picture := func(r rune) bool {
		return r >= 0x80 && r != utf8.RuneError && (unicode.IsSymbol(r) || strings.ContainsRune("‼⁉ℹ〰", r))
	}
	joined := func(r rune) bool { return unicode.In(r, joiningScripts...) && !invisible(r) }
	mark := unicode.Is(unicode.Mn, prev) && unicode.Is(unicode.Inherited, prev) && !invisible(prev)
	switch {
	case r == emojiStyle && next == keycap:
		return strings.ContainsRune("0123456789#*", prev)
	case r == textStyle || r == emojiStyle:
		return picture(prev)
	case unicode.Is(unicode.Variation_Selector, r):
		return unicode.In(prev, unicode.Han, unicode.Mongolian) && !invisible(prev)
	case r == zwj && picture(next):
		return picture(prev) || prev == emojiStyle
	}
	return (r == zwnj || r == zwj) && (strings.ContainsRune(viramas, prev) || ((joined(prev) || mark) && joined(next)))
}

func nextRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func writeCode(b *strings.Builder, r rune) {
	if r > 0xffff {
		fmt.Fprintf(b, "\\U%08x", r)
		return
	}
	fmt.Fprintf(b, "\\u%04x", r)
}

func showRunes(s string, show func(prev, r, next rune) bool) (out string, found bool) {
	var b strings.Builder
	b.Grow(len(s))
	var prev rune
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
		case r >= 0x80 && show(prev, r, nextRune(s[i+size:])):
			writeCode(&b, r)
			found = true
			r = 'x'
		default:
			b.WriteString(s[i : i+size])
		}
		prev = r
		i += size
	}
	return b.String(), found
}

func sanitizeStream(s string) (clean, rest string) {
	return sanitize(s, false)
}

func sanitize(s string, final bool) (clean, rest string) {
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
			n, ok := escapeLen(s[i:])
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

func escapeLen(s string) (n int, ok bool) {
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
