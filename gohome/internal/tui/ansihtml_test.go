package tui_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestAnsiToHTML_Escapes(t *testing.T) {
	if got := ansiToHTML("<a&b>"); got != "&lt;a&amp;b&gt;" {
		t.Errorf("got %q", got)
	}
}

func TestAnsiToHTML_Basic16(t *testing.T) {
	got := ansiToHTML("\x1b[31mx\x1b[0m")
	if !strings.Contains(got, "color:#cd3131") || !strings.Contains(got, ">x</span>") {
		t.Errorf("got %q", got)
	}
	if got := ansiToHTML("\x1b[92mx"); !strings.Contains(got, "color:#23d18b") {
		t.Errorf("bright fg: got %q", got)
	}
	if got := ansiToHTML("\x1b[44mx"); !strings.Contains(got, "background:#2472c8") {
		t.Errorf("bg: got %q", got)
	}
}

func TestAnsiToHTML_256(t *testing.T) {
	if got := ansiToHTML("\x1b[38;5;236mx"); !strings.Contains(got, "color:#303030") {
		t.Errorf("fg 236: got %q", got)
	}
	if got := ansiToHTML("\x1b[48;5;196mx"); !strings.Contains(got, "background:#ff0000") {
		t.Errorf("bg 196: got %q", got)
	}
	if got := ansiToHTML("\x1b[38;5;9mx"); !strings.Contains(got, "color:#f14c4c") {
		t.Errorf("fg 9: got %q", got)
	}
}

func TestAnsiToHTML_TrueColor(t *testing.T) {
	if got := ansiToHTML("\x1b[38;2;1;2;3mx"); !strings.Contains(got, "color:#010203") {
		t.Errorf("got %q", got)
	}
}

func TestAnsiToHTML_Attrs(t *testing.T) {
	cases := map[string]string{
		"\x1b[1mx": "font-weight:bold",
		"\x1b[2mx": "opacity:0.6",
		"\x1b[3mx": "font-style:italic",
		"\x1b[4mx": "text-decoration:underline",
	}
	for in, want := range cases {
		if got := ansiToHTML(in); !strings.Contains(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	got := ansiToHTML("\x1b[1;2mx\x1b[22my")
	if !strings.HasSuffix(got, "</span>y") {
		t.Errorf("22 should clear bold and dim: got %q", got)
	}
}

func TestAnsiToHTML_Reverse(t *testing.T) {
	got := ansiToHTML("\x1b[7m \x1b[0m")
	if !strings.Contains(got, "background:#d4d4d4") || !strings.Contains(got, "color:#1a1b1e") {
		t.Errorf("got %q", got)
	}
}

func TestAnsiToHTML_ResetAndDefaults(t *testing.T) {
	for _, in := range []string{"\x1b[31mx\x1b[0my", "\x1b[31mx\x1b[39my", "\x1b[41mx\x1b[49my"} {
		got := ansiToHTML(in)
		if !strings.HasSuffix(got, "</span>y") {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestAnsiToHTML_DropsOtherSequences(t *testing.T) {
	in := "\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\ \x1b[2Kend"
	if got := ansiToHTML(in); got != "link end" {
		t.Errorf("got %q", got)
	}
}

func TestAnsiToHTML_KeepsUnicode(t *testing.T) {
	if got := ansiToHTML("│└●你好"); got != "│└●你好" {
		t.Errorf("got %q", got)
	}
}

// ansiToHTML converts one rendered frame into HTML for the design gallery.
// SGR codes become <span style> runs; every other escape sequence is
// dropped. Newlines are kept, so callers wrap the result in <pre>.
func ansiToHTML(s string) string {
	var sb strings.Builder
	var st htmlSGR
	open := false
	flush := func(text string) {
		if text == "" {
			return
		}
		sb.WriteString(htmlEscape(text))
	}
	setState := func(next htmlSGR) {
		if next == st {
			return
		}
		if open {
			sb.WriteString("</span>")
			open = false
		}
		st = next
		if css := st.css(); css != "" {
			sb.WriteString(`<span style="` + css + `">`)
			open = true
		}
	}

	i := 0
	start := 0
	for i < len(s) {
		if s[i] != 0x1b || i+1 >= len(s) {
			i++
			continue
		}
		flush(s[start:i])
		switch s[i+1] {
		case '[': // CSI: params then a final byte in 0x40-0x7e.
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				next := st
				next.apply(s[i+2 : j])
				setState(next)
			}
			i = j + 1
		case ']': // OSC: ends at BEL or ESC \.
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			i = j
		default:
			i += 2
		}
		start = i
	}
	if start < len(s) {
		flush(s[start:])
	}
	if open {
		sb.WriteString("</span>")
	}
	return sb.String()
}

const (
	galleryFg = "#d4d4d4"
	galleryBg = "#1a1b1e"
)

var ansi16 = [16]string{
	"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
	"#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff",
}

// htmlSGR is the active text style. Colors are hex strings, "" for default.
type htmlSGR struct {
	fg, bg                                string
	bold, dim, italic, underline, reverse bool
}

func (s *htmlSGR) apply(params string) {
	if params == "" {
		*s = htmlSGR{}
		return
	}
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		n := atoiOr(ps[k], -1)
		switch {
		case n == 0:
			*s = htmlSGR{}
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
		case n >= 30 && n <= 37:
			s.fg = ansi16[n-30]
		case n >= 90 && n <= 97:
			s.fg = ansi16[n-90+8]
		case n >= 40 && n <= 47:
			s.bg = ansi16[n-40]
		case n >= 100 && n <= 107:
			s.bg = ansi16[n-100+8]
		case n == 39:
			s.fg = ""
		case n == 49:
			s.bg = ""
		case n == 38 || n == 48:
			var c string
			c, k = extendedColor(ps, k)
			if n == 38 {
				s.fg = c
			} else {
				s.bg = c
			}
		}
	}
}

// extendedColor parses "5;n" or "2;r;g;b" after a 38/48 at ps[k] and
// returns the color and the index of the last consumed param.
func extendedColor(ps []string, k int) (string, int) {
	if k+1 >= len(ps) {
		return "", k
	}
	switch ps[k+1] {
	case "5":
		if k+2 < len(ps) {
			return xterm256(atoiOr(ps[k+2], 0)), k + 2
		}
	case "2":
		if k+4 < len(ps) {
			return fmt.Sprintf("#%02x%02x%02x", atoiOr(ps[k+2], 0)&0xff, atoiOr(ps[k+3], 0)&0xff, atoiOr(ps[k+4], 0)&0xff), k + 4
		}
	}
	return "", len(ps)
}

func xterm256(n int) string {
	switch {
	case n < 0 || n > 255:
		return ""
	case n < 16:
		return ansi16[n]
	case n < 232:
		levels := [6]int{0, 95, 135, 175, 215, 255}
		n -= 16
		return fmt.Sprintf("#%02x%02x%02x", levels[n/36], levels[(n/6)%6], levels[n%6])
	default:
		g := 8 + 10*(n-232)
		return fmt.Sprintf("#%02x%02x%02x", g, g, g)
	}
}

func (s htmlSGR) css() string {
	fg, bg := s.fg, s.bg
	if s.reverse {
		if fg == "" {
			fg = galleryFg
		}
		if bg == "" {
			bg = galleryBg
		}
		fg, bg = bg, fg
	}
	var parts []string
	if fg != "" {
		parts = append(parts, "color:"+fg)
	}
	if bg != "" {
		parts = append(parts, "background:"+bg)
	}
	if s.bold {
		parts = append(parts, "font-weight:bold")
	}
	if s.dim {
		parts = append(parts, "opacity:0.6")
	}
	if s.italic {
		parts = append(parts, "font-style:italic")
	}
	if s.underline {
		parts = append(parts, "text-decoration:underline")
	}
	return strings.Join(parts, ";")
}

func atoiOr(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
