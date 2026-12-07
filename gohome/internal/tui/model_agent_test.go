package tui

import (
	"strings"
	"testing"
)

func TestAppendStreamTextLong(t *testing.T) {
	var e TimelineEntry
	for i := 0; i < 10000; i++ {
		appendStreamText(&e, "ab")
	}
	if e.Text != strings.Repeat("ab", 10000) {
		t.Errorf("text length %d, want 20000", len(e.Text))
	}
}

func TestAppendStreamTextAfterTextReplaced(t *testing.T) {
	var e TimelineEntry
	appendStreamText(&e, "a")
	e.Text = "z"
	appendStreamText(&e, "b")
	if e.Text != "zb" {
		t.Errorf("got %q, want zb", e.Text)
	}
}

func BenchmarkAppendStreamText(b *testing.B) {
	e := TimelineEntry{Text: strings.Repeat("x", 1<<20)}
	delta := strings.Repeat("y", 20)
	b.ReportAllocs()
	for b.Loop() {
		appendStreamText(&e, delta)
	}
}
