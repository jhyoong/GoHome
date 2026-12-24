package tools

import "testing"

func TestMatchEdit(t *testing.T) {
	for _, c := range []struct {
		name, content, old, new string
		wantOld, wantNew        string
		count                   int
	}{
		{"plain", "a b a", "a", "c", "a", "c", 2},
		{"LF text in a CRLF file", "a\r\nb\r\n", "a\nb", "a\nB", "a\r\nb", "a\r\nB", 1},
		{"no match", "a\r\n", "x\ny", "z", "x\r\ny", "z", 0},
		{"LF file", "a\n", "x\ny", "z", "x\ny", "z", 0},
	} {
		o, n, count := MatchEdit(c.content, c.old, c.new)
		if o != c.wantOld || n != c.wantNew || count != c.count {
			t.Errorf("%s: %q, %q, %d; want %q, %q, %d", c.name, o, n, count, c.wantOld, c.wantNew, c.count)
		}
	}
}
