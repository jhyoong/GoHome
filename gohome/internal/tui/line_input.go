package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type lineInput struct {
	buf    string
	secret bool
}

func (in *lineInput) add(s string) {
	s = strings.ReplaceAll(s, "\x00", "")
	if !in.secret {
		s = cleanInput(in.buf, s)
	}
	in.buf += s
}

func (in *lineInput) paste(s string) {
	if in.secret {
		in.buf += onlyVisible(s)
		return
	}
	in.buf += cleanInputLine(s)
}

func (in *lineInput) backspace() {
	_, size := utf8.DecodeLastRuneInString(in.buf)
	in.buf = in.buf[:len(in.buf)-size]
}

func (in *lineInput) view(width int) string {
	if in.secret {
		return inputView(strings.Repeat("•", utf8.RuneCountInString(in.buf)), width)
	}
	return inputView(in.buf, width)
}

func inputView(text string, width int) string {
	room := max(width-1, 0)
	shown := text
	if room == 0 {
		shown = ""
	}
	for cut := ansi.StringWidth(text) - room + 1; ansi.StringWidth(shown) > room; cut++ {
		shown = ansi.TruncateLeft(text, cut, "…")
	}
	return shown + "\x1b[7m \x1b[0m"
}
