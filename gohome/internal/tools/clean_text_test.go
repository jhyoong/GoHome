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
