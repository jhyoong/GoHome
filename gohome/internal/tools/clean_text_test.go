package tools

import "testing"

func TestCleanText(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"csi", "a\x1b[31mred\x1b[0m", "ared"},
		{"osc", "x\x1b]52;c;aGk=\x07y", "xy"},
		{"osc st", "x\x1b]0;title\x1b\\y", "xy"},
		{"crlf", "a\r\nb", "a\nb"},
		{"tab newline", "tab\tok\n", "tab\tok\n"},
		{"rlo", "\u202eevil", "evil"},
		{"bidi marks", "\u200fx\u2066y", "xy"},
		{"invalid utf8", "bad\xffbyte", "badbyte"},
		{"c1", "\u0085c1", "c1"},
		{"lone esc keeps newline", "a\x1b\nb", "a\nb"},
		{"lone esc keeps multibyte", "a\x1bé b", "aé b"},
		{"esc at end", "a\x1b", "a"},
		{"c1 csi", "a\u009b31mb", "ab"},
		{"c1 csi malformed keeps newline", "a\u009b\nb", "a\nb"},
		{"esc csi malformed keeps newline", "a\x1b[1\nb", "a\nb"},
		{"esc csi malformed keeps multibyte", "a\x1b[é", "aé"},
		{"del", "a\x7fb", "ab"},
		{"unicode", "café 日本", "café 日本"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanText(tt.in); got != tt.want {
				t.Errorf("cleanText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsBidiControl(t *testing.T) {
	for _, r := range []rune{0x061c, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069} {
		if !IsBidiControl(r) {
			t.Errorf("IsBidiControl(%U) = false, want true", r)
		}
	}
	for _, r := range []rune{'a', 0x200d, 0x2029, 0x202f, 0x2065, 0x206a} {
		if IsBidiControl(r) {
			t.Errorf("IsBidiControl(%U) = true, want false", r)
		}
	}
}
