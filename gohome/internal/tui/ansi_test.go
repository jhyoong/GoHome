package tui

import (
	"strings"
	"testing"
)

func TestVisualWidth(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"hello", 5},
		{"", 0},
		{"\x1b[31mred\x1b[0m", 3},
		{"\x1b[1;32mbold green\x1b[0m", 10},
		{"日本語", 6},
		{"\x1b[34m日本\x1b[0m", 4},
		{"a\x1b[38;2;255;0;0mb\x1b[0mc", 3},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := VisualWidth(tt.input)
			if got != tt.want {
				t.Errorf("VisualWidth(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestTruncateText(t *testing.T) {
	tests := []struct {
		input string
		width int
		want  string
	}{
		{"hello world", 5, "hello"},
		{"hello", 10, "hello"},
		{"\x1b[31mhello world\x1b[0m", 5, "\x1b[31mhello\x1b[0m"},
		{"日本語テスト", 6, "日本語"},
		{"", 5, ""},
		{"abc", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := TruncateText(tt.input, tt.width)
			if got != tt.want {
				t.Errorf("TruncateText(%q, %d) = %q, want %q", tt.input, tt.width, got, tt.want)
			}
		})
	}
}

func TestWrapText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		width int
		want  []string
	}{
		{"short", "hello", 80, []string{"hello"}},
		{"exact", "hello", 5, []string{"hello"}},
		{"wrap at word", "hello world foo", 11, []string{"hello world", "foo"}},
		{"word moves to next line", "aaa bbb ccc", 5, []string{"aaa", "bbb", "ccc"}},
		{"long word after short", "ab abcdefgh", 5, []string{"ab", "abcde", "fgh"}},
		{"force break", "abcdefghij", 5, []string{"abcde", "fghij"}},
		{"empty", "", 80, []string{""}},
		{"preserves ansi", "\x1b[31mhello world\x1b[0m", 5, []string{"\x1b[31mhello\x1b[0m", "\x1b[31mworld\x1b[0m"}},
		{"single newline", "hello\nworld", 80, []string{"hello", "world"}},
		{"newline mid wrap", "aaa bbb\nccc ddd", 7, []string{"aaa bbb", "ccc ddd"}},
		{"multiple newlines", "a\n\nb", 80, []string{"a", "", "b"}},
		{"trailing newline", "hello\n", 80, []string{"hello", ""}},
		{"newline with wrapping", "hello world\nfoo bar baz", 11, []string{"hello world", "foo bar baz"}},
		{"ansi across newlines", "\x1b[31mhello\nworld\x1b[0m", 80, []string{"\x1b[31mhello\x1b[0m", "\x1b[31mworld\x1b[0m"}},
		{"indent kept", "for x:\n    if x:\n        rm(x)\n    keep(x)", 40, []string{"for x:", "    if x:", "        rm(x)", "    keep(x)"}},
		{"indent kept on a wrapped line", "    aaa bbb ccc", 11, []string{"    aaa bbb", "ccc"}},
		{"long word stays beside its indent", "    abcdefgh", 8, []string{"    abcd", "efgh"}},
		{"space at a break dropped", "aaaa     bbb", 6, []string{"aaaa", "bbb"}},
		{"indent of half the line", "      abc def", 12, []string{"      abc", "def"}},
		{"deeper indent is counted", strings.Repeat(" ", 200) + "abc", 40, []string{"[200 spaces] abc"}},
		{"short mark", strings.Repeat(" ", 200) + "abcd ef", 12, []string{"[200] abcd", "ef"}},
		{"mark wider than the line", strings.Repeat(" ", 200) + "日", 3, []string{"[20", "0]", "日"}},
		{"only spaces", "     ", 3, []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WrapText(tt.input, tt.width)
			if len(got) != len(tt.want) {
				t.Fatalf("WrapText(%q, %d) returned %d lines, want %d:\n  got:  %q\n  want: %q",
					tt.input, tt.width, len(got), len(tt.want), got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("line %d: got %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestWrapTextSGRState(t *testing.T) {
	tests := []struct {
		name  string
		input string
		width int
		want  []string
	}{
		{"combined state", "\x1b[1m\x1b[36mhello world\x1b[0m", 5,
			[]string{"\x1b[1m\x1b[36mhello\x1b[0m", "\x1b[1;36mworld\x1b[0m"}},
		{"partial off", "\x1b[1;4mhello\x1b[24m world\x1b[0m", 5,
			[]string{"\x1b[1;4mhello\x1b[24m\x1b[0m", "\x1b[1mworld\x1b[0m"}},
		{"reset in dropped space", "\x1b[1mhello \x1b[0mworld", 5,
			[]string{"\x1b[1mhello\x1b[0m", "world"}},
		{"256 colour", "\x1b[38;5;12mhello world\x1b[0m", 5,
			[]string{"\x1b[38;5;12mhello\x1b[0m", "\x1b[38;5;12mworld\x1b[0m"}},
		{"ansi before the indent", "\x1b[31m hi", 80, []string{"\x1b[31m hi\x1b[0m"}},
		{"zero width char", "a \u200b b", 80, []string{"a \u200b b"}},
		{"ansi inside the indent", "  \x1b[31m  hi", 80, []string{"  \x1b[31m  hi\x1b[0m"}},
		{"ansi inside a deep indent", "   \x1b[31m   hi", 8, []string{"\x1b[31m[6] hi\x1b[0m"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WrapText(tt.input, tt.width)
			if len(got) != len(tt.want) {
				t.Fatalf("WrapText(%q, %d) = %q, want %q", tt.input, tt.width, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("line %d: got %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestHardWrapText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		width int
		want  []string
	}{
		{"fits", "    foo", 10, []string{"    foo"}},
		{"keeps spaces", "    foo bar baz", 8, []string{"    foo ", "bar baz"}},
		{"colour carried", "\x1b[31mabcdefgh\x1b[0m", 4, []string{"\x1b[31mabcd\x1b[0m", "\x1b[31mefgh\x1b[0m"}},
		{"newlines", "ab\ncdef", 2, []string{"ab", "cd", "ef"}},
		{"wide on narrow", "日本", 1, []string{"日", "本"}},
		{"empty", "", 5, []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := HardWrapText(tt.input, tt.width)
			if len(got) != len(tt.want) {
				t.Fatalf("HardWrapText(%q, %d) = %q, want %q", tt.input, tt.width, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("line %d: got %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}
