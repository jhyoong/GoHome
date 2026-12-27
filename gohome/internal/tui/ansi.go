package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rivo/uniseg"
)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\][^\x1b]*\x1b\\`)

var sgrSequence = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var osc8Sequence = regexp.MustCompile(`\x1b\]8;[^;\x1b]*;([^\x1b]*)\x1b\\`)

const osc8Close = "\x1b]8;;\x1b\\"

func StripAnsi(s string) string {
	return ansiEscape.ReplaceAllString(s, "")
}

func VisualWidth(s string) int {
	clean := StripAnsi(s)
	return uniseg.StringWidth(clean)
}

func TruncateText(s string, maxWidth int) string {
	if maxWidth <= 0 || s == "" {
		return ""
	}
	if VisualWidth(s) <= maxWidth {
		return s
	}

	var out strings.Builder
	col := 0
	var state sgrState
	i := 0

	for i < len(s) {
		if s[i] == '\x1b' {
			loc := ansiEscape.FindStringIndex(s[i:])
			if loc != nil && loc[0] == 0 {
				seq := s[i : i+loc[1]]
				out.WriteString(seq)
				state.applyAll(seq)
				i += loc[1]
				continue
			}
		}

		cluster, rest, _, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
		w := uniseg.StringWidth(cluster)

		if col+w > maxWidth {
			break
		}
		col += w
		out.WriteString(cluster)
		i += len(s[i:]) - len(rest)
	}

	out.WriteString(state.end())
	return out.String()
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
	if maxWidth < 1 {
		maxWidth = 1
	}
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
			line := prefix + chunk
			line += state.end()
			lines = append(lines, line)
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
		if s[i] != '\x1b' {
			break
		}
		loc := ansiEscape.FindStringIndex(s[i:])
		if loc == nil || loc[0] != 0 {
			break
		}
		codes += s[i : i+loc[1]]
		i += loc[1]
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

func wrapSingleLine(s string, maxWidth int, state sgrState) ([]string, sgrState) {
	if s == "" {
		return []string{""}, state
	}

	var lines []string
	if maxWidth < 1 {
		maxWidth = 1
	}
	s = markDeepIndent(s, maxWidth)
	var currentLine strings.Builder
	currentWidth := 0

	type token struct {
		text  string
		width int
	}

	var tokens []token
	i := 0
	var cur strings.Builder
	curWidth := 0
	inSpace := false
	for i < len(s) {
		if s[i] == '\x1b' {
			loc := ansiEscape.FindStringIndex(s[i:])
			if loc != nil && loc[0] == 0 {
				cur.WriteString(s[i : i+loc[1]])
				i += loc[1]
				continue
			}
		}

		cluster, rest, _, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
		cWidth := uniseg.StringWidth(cluster)
		isCurrentSpace := cluster == " "

		if isCurrentSpace != inSpace {
			if cur.Len() > 0 {
				tokens = append(tokens, token{cur.String(), curWidth})
				cur.Reset()
				curWidth = 0
			}
			inSpace = isCurrentSpace
		}
		cur.WriteString(cluster)
		curWidth += cWidth
		i += len(s[i:]) - len(rest)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, token{cur.String(), curWidth})
	}

	flushLine := func() {
		currentLine.WriteString(state.end())
		lines = append(lines, currentLine.String())
		currentLine.Reset()
		currentWidth = 0
		currentLine.WriteString(state.start())
	}

	currentLine.WriteString(state.start())

	var pending strings.Builder
	pendingWidth := 0
	inIndent := true
	writePending := func(keep bool) {
		if keep && (inIndent || currentWidth > 0) && currentWidth+pendingWidth <= maxWidth {
			currentLine.WriteString(pending.String())
			currentWidth += pendingWidth
		} else {
			for _, seq := range ansiEscape.FindAllString(pending.String(), -1) {
				currentLine.WriteString(seq)
			}
		}
		state.applyAll(pending.String())
		pending.Reset()
		pendingWidth = 0
	}

	for _, tok := range tokens {
		isSpace := strings.TrimFunc(StripAnsi(tok.text), func(r rune) bool { return r == ' ' }) == "" &&
			strings.Contains(tok.text, " ")
		if isSpace {
			pending.WriteString(tok.text)
			pendingWidth += tok.width
			continue
		}

		wordText := tok.text
		wordWidth := tok.width

		if wordWidth == 0 {
			writePending(true)
			currentLine.WriteString(wordText)
			state.applyAll(wordText)
			continue
		}

		if !inIndent && currentWidth+pendingWidth+wordWidth > maxWidth {
			writePending(false)
			flushLine()
		} else {
			writePending(true)
		}
		inIndent = false

		for wordWidth > 0 {
			remaining := maxWidth - currentWidth
			if remaining <= 0 {
				flushLine()
				remaining = maxWidth
			}

			if wordWidth <= remaining {
				currentLine.WriteString(wordText)
				currentWidth += wordWidth
				state.applyAll(wordText)
				wordWidth = 0
			} else {
				chunk, rest2, chunkWidth := takeColumns(wordText, remaining)
				if chunk == "" && currentWidth == 0 {
					chunk, rest2 = takeGrapheme(wordText)
					chunkWidth = VisualWidth(chunk)
				}
				currentLine.WriteString(chunk)
				state.applyAll(chunk)
				flushLine()

				wordText = rest2
				wordWidth -= chunkWidth
			}
		}
	}
	writePending(!inIndent)

	if state.active() && len(StripAnsi(currentLine.String())) > 0 {
		currentLine.WriteString(ansiReset)
	}
	if state.link != "" {
		currentLine.WriteString(osc8Close)
	}
	lines = append(lines, currentLine.String())

	return lines, state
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
	var prefix strings.Builder
	col := 0
	i := 0

	for i < len(s) {
		if s[i] == '\x1b' {
			loc := ansiEscape.FindStringIndex(s[i:])
			if loc != nil && loc[0] == 0 {
				seq := s[i : i+loc[1]]
				prefix.WriteString(seq)
				i += loc[1]
				continue
			}
		}

		cluster, rest, _, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
		w := uniseg.StringWidth(cluster)
		if col+w > maxWidth {
			return prefix.String(), s[i:], col
		}
		col += w
		prefix.WriteString(cluster)
		i += len(s[i:]) - len(rest)
	}
	return prefix.String(), "", col
}

func takeGrapheme(s string) (string, string) {
	i := 0
	for i < len(s) && s[i] == '\x1b' {
		loc := ansiEscape.FindStringIndex(s[i:])
		if loc == nil || loc[0] != 0 {
			break
		}
		i += loc[1]
	}
	if i >= len(s) {
		return s, ""
	}
	_, rest, _, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
	end := len(s) - len(rest)
	return s[:end], s[end:]
}
