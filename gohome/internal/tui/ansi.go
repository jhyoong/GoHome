package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\][^\x1b]*\x1b\\`)

var sgrSequence = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var osc8Sequence = regexp.MustCompile(`\x1b\]8;[^;\x1b]*;([^\x1b]*)\x1b\\`)

var escapeAtStart = regexp.MustCompile(`^(?:` + ansiEscape.String() + `)`)

const osc8Close = "\x1b]8;;\x1b\\"

func StripAnsi(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	return ansiEscape.ReplaceAllString(s, "")
}

func VisualWidth(s string) int {
	s = StripAnsi(s)
	if !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) {
		return len(s)
	}
	return uniseg.StringWidth(s)
}

func TruncateText(s string, maxWidth int) string {
	if maxWidth <= 0 || s == "" {
		return ""
	}
	if VisualWidth(s) <= maxWidth {
		return s
	}

	col := 0
	var state sgrState
	rest := s
	for rest != "" {
		piece, next, w, _ := nextPiece(rest)
		if col+w > maxWidth {
			break
		}
		col += w
		state.applyAll(piece)
		rest = next
	}
	return s[:len(s)-len(rest)] + state.end()
}

func leadingEscape(s string) string {
	if s == "" || s[0] != '\x1b' {
		return ""
	}
	return escapeAtStart.FindString(s)
}

func nextCluster(s string) (cluster, rest string, width int) {
	if s != "" && s[0] >= ' ' && s[0] <= '~' && (len(s) == 1 || s[1] < utf8.RuneSelf) {
		return s[:1], s[1:], 1
	}
	cluster, rest, width, _ = uniseg.FirstGraphemeClusterInString(s, -1)
	return cluster, rest, width
}

func nextPiece(s string) (piece, rest string, width int, escape bool) {
	if esc := leadingEscape(s); esc != "" {
		return esc, s[len(esc):], 0, true
	}
	piece, rest, width = nextCluster(s)
	return piece, rest, width, false
}

func WrapText(s string, maxWidth int) []string {
	if s == "" {
		return []string{""}
	}

	segments := strings.Split(s, "\n")
	var all []string
	var state sgrState
	for _, seg := range segments {
		var lines []string
		lines, state = wrapSingleLine(seg, maxWidth, state)
		all = append(all, lines...)
	}
	return all
}

func HardWrapText(s string, maxWidth int) []string {
	maxWidth = max(maxWidth, 1)
	var lines []string
	var state sgrState
	for _, seg := range strings.Split(s, "\n") {
		prefix := state.start()
		rest := seg
		for {
			chunk, next := takeWidth(rest, maxWidth)
			if next != "" && StripAnsi(chunk) == "" {
				chunk, next = takeGrapheme(rest)
				if VisualWidth(next) == 0 {
					chunk, next = chunk+next, ""
				}
			}
			state.applyAll(chunk)
			lines = append(lines, prefix+chunk+state.end())
			if next == "" {
				break
			}
			prefix = state.start()
			rest = next
		}
	}
	return lines
}

func reapplyAfterReset(s, seq string) string {
	return strings.NewReplacer(ansiReset, ansiReset+seq, "\x1b[m", ansiReset+seq).Replace(s)
}

func markDeepIndent(s string, width int) string {
	spaces, i, codes := 0, 0, ""
	for i < len(s) {
		if s[i] == ' ' {
			spaces++
			i++
			continue
		}
		esc := leadingEscape(s[i:])
		if esc == "" {
			break
		}
		codes += esc
		i += len(esc)
	}
	if spaces <= width/2 || i == len(s) {
		return s
	}
	mark := fmt.Sprintf("[%d spaces] ", spaces)
	if len(mark) > width/2 {
		mark = fmt.Sprintf("[%d] ", spaces)
	}
	return codes + mark + s[i:]
}

type word struct {
	text  string
	width int
	space bool
}

func splitWords(s string) []word {
	var words []word
	var cur word
	start := 0
	for rest := s; rest != ""; {
		piece, next, w, escape := nextPiece(rest)
		at := len(s) - len(rest)
		if space := piece == " "; space != cur.space && !escape {
			if at > start {
				cur.text = s[start:at]
				words = append(words, cur)
			}
			start, cur = at, word{space: space}
		}
		cur.width += w
		rest = next
	}
	if start < len(s) {
		cur.text = s[start:]
		words = append(words, cur)
	}
	return words
}

func wrapSingleLine(s string, maxWidth int, state sgrState) ([]string, sgrState) {
	if s == "" {
		return []string{""}, state
	}
	maxWidth = max(maxWidth, 1)

	var lines []string
	var line strings.Builder
	lineWidth := 0
	line.WriteString(state.start())
	write := func(text string, width int) {
		line.WriteString(text)
		lineWidth += width
		state.applyAll(text)
	}
	flushLine := func() {
		line.WriteString(state.end())
		lines = append(lines, line.String())
		line.Reset()
		lineWidth = 0
		line.WriteString(state.start())
	}

	var pending word
	inIndent := true
	writePending := func(keep bool) {
		if keep && (inIndent || lineWidth > 0) && lineWidth+pending.width <= maxWidth {
			write(pending.text, pending.width)
		} else {
			write(strings.Join(ansiEscape.FindAllString(pending.text, -1), ""), 0)
		}
		pending = word{}
	}

	for _, w := range splitWords(markDeepIndent(s, maxWidth)) {
		if w.space {
			pending = w
			continue
		}
		if w.width == 0 {
			writePending(true)
			write(w.text, 0)
			continue
		}
		wrap := !inIndent && lineWidth+pending.width+w.width > maxWidth
		writePending(!wrap)
		if wrap {
			flushLine()
		}
		inIndent = false

		for w.width > maxWidth-lineWidth {
			if lineWidth >= maxWidth {
				flushLine()
				continue
			}
			chunk, rest, width := takeColumns(w.text, maxWidth-lineWidth)
			if chunk == "" && lineWidth == 0 {
				chunk, rest = takeGrapheme(w.text)
				width = VisualWidth(chunk)
			}
			write(chunk, width)
			flushLine()
			w.text, w.width = rest, w.width-width
		}
		if w.width > 0 {
			write(w.text, w.width)
		}
	}
	writePending(!inIndent)

	if state.active() && StripAnsi(line.String()) != "" {
		line.WriteString(ansiReset)
	}
	if state.link != "" {
		line.WriteString(osc8Close)
	}
	return append(lines, line.String()), state
}

type sgrState struct {
	bold, dim, italic, underline, reverse bool
	fg, bg                                string
	link                                  string
}

func (s sgrState) active() bool {
	s.link = ""
	return s != sgrState{}
}

func (s sgrState) start() string {
	out := s.seq()
	if s.link != "" {
		out += "\x1b]8;;" + s.link + "\x1b\\"
	}
	return out
}

func (s sgrState) end() string {
	out := ""
	if s.active() {
		out = ansiReset
	}
	if s.link != "" {
		out += osc8Close
	}
	return out
}

func (s sgrState) seq() string {
	var codes []string
	for _, a := range []struct {
		on   bool
		code string
	}{{s.bold, "1"}, {s.dim, "2"}, {s.italic, "3"}, {s.underline, "4"}, {s.reverse, "7"}} {
		if a.on {
			codes = append(codes, a.code)
		}
	}
	if s.fg != "" {
		codes = append(codes, s.fg)
	}
	if s.bg != "" {
		codes = append(codes, s.bg)
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

func (s *sgrState) applyAll(text string) {
	if !strings.Contains(text, "\x1b") {
		return
	}
	for _, m := range sgrSequence.FindAllString(text, -1) {
		s.apply(m)
	}
	if m := osc8Sequence.FindAllStringSubmatch(text, -1); len(m) > 0 {
		s.link = m[len(m)-1][1]
	}
}

func (s *sgrState) apply(seq string) {
	params := strings.Split(seq[2:len(seq)-1], ";")
	for i := 0; i < len(params); i++ {
		n := 0
		if params[i] != "" {
			var err error
			if n, err = strconv.Atoi(params[i]); err != nil {
				continue
			}
		}
		switch {
		case n == 0:
			*s = sgrState{link: s.link}
		case n == 1:
			s.bold = true
		case n == 2:
			s.dim = true
		case n == 3:
			s.italic = true
		case n == 4:
			s.underline = true
		case n == 7:
			s.reverse = true
		case n == 22:
			s.bold, s.dim = false, false
		case n == 23:
			s.italic = false
		case n == 24:
			s.underline = false
		case n == 27:
			s.reverse = false
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			s.fg = params[i]
		case n == 39:
			s.fg = ""
		case n >= 40 && n <= 47, n >= 100 && n <= 107:
			s.bg = params[i]
		case n == 49:
			s.bg = ""
		case n == 38 || n == 48:
			end := i + 1
			if end < len(params) && params[end] == "5" {
				end += 2
			} else if end < len(params) && params[end] == "2" {
				end += 4
			}
			if end > len(params) {
				end = len(params)
			}
			val := strings.Join(params[i:end], ";")
			if n == 38 {
				s.fg = val
			} else {
				s.bg = val
			}
			i = end - 1
		}
	}
}

func takeWidth(s string, maxWidth int) (string, string) {
	chunk, rest, _ := takeColumns(s, maxWidth)
	return chunk, rest
}

func takeColumns(s string, maxWidth int) (chunk, rest string, width int) {
	rest = s
	for rest != "" {
		_, next, w, escape := nextPiece(rest)
		if width+w > maxWidth && !escape {
			break
		}
		width += w
		rest = next
	}
	return s[:len(s)-len(rest)], rest, width
}

func takeGrapheme(s string) (string, string) {
	rest := s
	for esc := leadingEscape(rest); esc != ""; esc = leadingEscape(rest) {
		rest = rest[len(esc):]
	}
	_, rest, _ = nextCluster(rest)
	return s[:len(s)-len(rest)], rest
}
