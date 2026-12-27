package tui_test

import (
	"cmp"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAnsiToHTML(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"escapes", "<a&b>", "&lt;a&amp;b&gt;"},
		{"keeps unicode", "│└●你好\n", "│└●你好\n"},
		{"16 colours", "\x1b[31mx\x1b[0m", `<span style="color:#cd3131">x</span>`},
		{"bright", "\x1b[92mx", `<span style="color:#23d18b">x</span>`},
		{"background", "\x1b[44mx", `<span style="background:#2472c8">x</span>`},
		{"256 grey", "\x1b[38;5;236mx", `<span style="color:#303030">x</span>`},
		{"256 cube", "\x1b[48;5;196mx", `<span style="background:#ff0000">x</span>`},
		{"256 of the first 16", "\x1b[38;5;9mx", `<span style="color:#f14c4c">x</span>`},
		{"true colour", "\x1b[38;2;1;2;3mx", `<span style="color:#010203">x</span>`},
		{"attributes", "\x1b[1;2;3;4mx", `<span style="font-weight:bold;opacity:0.6;font-style:italic;text-decoration:underline">x</span>`},
		{"22 clears bold and dim", "\x1b[1;2mx\x1b[22my", `<span style="font-weight:bold;opacity:0.6">x</span>y`},
		{"reverse", "\x1b[7m \x1b[0m", `<span style="color:#1a1b1e;background:#d4d4d4"> </span>`},
		{"reset", "\x1b[31mx\x1b[0my", `<span style="color:#cd3131">x</span>y`},
		{"default colour", "\x1b[31mx\x1b[39my", `<span style="color:#cd3131">x</span>y`},
		{"default background", "\x1b[41mx\x1b[49my", `<span style="background:#cd3131">x</span>y`},
		{"drops other sequences", "\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\ \x1b[2Kend", "link end"},
	} {
		if got := ansiToHTML(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func ansiToHTML(s string) string {
	var sb strings.Builder
	var st htmlSGR
	css, state := "", byte(0)
	p := ansi.NewParser()
	setCSS := func(next string) {
		if next != css && css != "" {
			sb.WriteString("</span>")
		}
		if next != css && next != "" {
			sb.WriteString(`<span style="` + next + `">`)
		}
		css = next
	}
	for len(s) > 0 {
		seq, _, n, next := ansi.DecodeSequence(s, state, p)
		s, state = s[n:], next
		switch {
		case seq[0] != ansi.ESC:
			sb.WriteString(htmlEscape(seq))
		case strings.HasPrefix(seq, "\x1b[") && p.Command() == 'm':
			st.apply(p.Params())
			setCSS(st.css())
		}
	}
	setCSS("")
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

type htmlSGR struct {
	fg, bg                                string
	bold, dim, italic, underline, reverse bool
}

func (s *htmlSGR) apply(params ansi.Params) {
	if len(params) == 0 {
		*s = htmlSGR{}
	}
	for i := 0; i < len(params); i++ {
		switch n := params[i].Param(0); {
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
			var c color.Color
			i += max(ansi.ReadStyleColor(params[i:], &c), 1) - 1
			if n == 38 {
				s.fg = hexColor(c)
			} else {
				s.bg = hexColor(c)
			}
		}
	}
}

func hexColor(c color.Color) string {
	if i, ok := c.(ansi.IndexedColor); ok && i < 16 {
		return ansi16[i]
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func (s htmlSGR) css() string {
	fg, bg := s.fg, s.bg
	if s.reverse {
		fg = cmp.Or(fg, galleryFg)
		bg = cmp.Or(bg, galleryBg)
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

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
