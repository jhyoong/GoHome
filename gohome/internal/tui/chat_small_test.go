package tui

import (
	"strings"
	"testing"
	"time"
)

func TestFadedLinesAreDimToTheEnd(t *testing.T) {
	tl := benchTimeline(40)
	c := &ChatComponent{timeline: &tl, maxHeight: 5, cursor: -1}
	total := c.countLines(80)
	for top := 1; top+5 < total; top++ {
		c.scrollTop = top
		lines := c.Render(80)
		for _, i := range []int{0, 4} {
			dim := false
			for rest := lines[i]; rest != ""; {
				if loc := ansiEscape.FindStringIndex(rest); loc != nil && loc[0] == 0 {
					var s sgrState
					s.dim = dim
					s.applyAll(rest[:loc[1]])
					dim, rest = s.dim, rest[loc[1]:]
					continue
				}
				if !dim && rest[0] != ' ' {
					t.Fatalf("top %d line %d: not dim at %q", top, i, rest)
				}
				rest = rest[1:]
			}
		}
	}
}

func TestFormatTokens(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1.0k", 200_000: "200.0k", 999_949: "999.9k",
		999_950: "1.0M", 1_000_000: "1.0M", 1_048_576: "1.0M", 2_500_000: "2.5M"} {
		if got := formatTokens(n); got != want {
			t.Errorf("formatTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFileSearchCountsTheRowsOutOfView(t *testing.T) {
	p := NewFileSearchPopup()
	results := make([]ScoredResult, maxVisibleFiles+2)
	for i := range results {
		results[i].Path = strings.Repeat("a", i+1)
	}
	p.SetResults("", results)
	note := func() string { lines := p.Render(40); return lines[len(lines)-2] }
	if got := note(); got != "  ... 2 more" {
		t.Errorf("at the top: %q", got)
	}
	for range maxVisibleFiles {
		p.MoveDown()
	}
	if got := note(); got != "  ... 1 more" {
		t.Errorf("one row down: %q", got)
	}
	p.MoveDown()
	if got := note(); got != "  ... 2 above" {
		t.Errorf("at the end: %q", got)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Millisecond: "20ms", 1250 * time.Millisecond: "1.2s",
		59 * time.Second: "59.0s", 125 * time.Second: "2m05s", 2 * time.Hour: "2h00m"} {
		if got := formatDuration(d); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
