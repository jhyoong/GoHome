package tui

import "testing"

// TestChat_ScrollOneLineAtATime checks that every scroll position shows the
// lines that start at scrollTop, including positions where the window's last
// line is the blank line before an entry.
func TestChat_ScrollOneLineAtATime(t *testing.T) {
	tl := benchTimeline(40)
	const width, height = 120, 5
	c := &ChatComponent{timeline: &tl, maxHeight: height, cursor: -1}
	full := (&ChatComponent{timeline: &tl, cursor: -1}).Render(width)
	for top := 0; top+height <= len(full); top++ {
		c.scrollTop = top
		got := c.Render(width)
		if len(got) != height {
			t.Fatalf("scrollTop %d: %d lines, want %d", top, len(got), height)
		}
		// The first and last line are dimmed; compare the middle lines.
		for i := 1; i < height-1; i++ {
			if got[i] != full[top+i] {
				t.Fatalf("scrollTop %d line %d = %q, want %q", top, i, got[i], full[top+i])
			}
		}
	}
}
