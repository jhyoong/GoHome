package tui

import (
	"slices"
	"strings"
	"testing"
)

// selectedFrameTimeline has a tall tool entry among short ones, so a cursor
// on it is cut off at the top, the bottom or both.
func selectedFrameTimeline() []TimelineEntry {
	tl := benchTimeline(6)
	tall := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: "ls -la", Status: "success",
		Expanded:   true,
		ToolResult: strings.Repeat("a long line of tool output that may wrap around at narrow widths\n", 40)}
	return slices.Insert(tl, 3, tall)
}

// expectedFrame builds the frame for a view that starts at top from the full
// render: the cursor entry's lines are styled in the full render, then the
// window is cut out and its edge lines are dimmed.
func expectedFrame(tl []TimelineEntry, width, height, cursor, top int) []string {
	base := &ChatComponent{timeline: &tl, cursor: -1}
	all := slices.Clone(base.Render(width))
	lay := base.layout(width)
	if cursor >= 0 && lay.counts[cursor] > 0 {
		from := lay.starts[cursor]
		to := from + lay.counts[cursor]
		selectLines(tl[cursor].Kind, all, from, to, width)
	}
	if len(all) <= height {
		return all
	}
	out := slices.Clone(all[top : top+height])
	if top > 0 {
		out[0] = ansiDim + out[0] + ansiReset
	}
	if top+height < len(all) {
		out[height-1] = ansiDim + out[height-1] + ansiReset
	}
	return out
}

// TestChat_SelectedFramesMatchFullRender renders every cursor and scroll
// position and compares each frame with one cut from the fully rendered and
// styled timeline.
func TestChat_SelectedFramesMatchFullRender(t *testing.T) {
	for _, width := range []int{40, 80, 120} {
		for _, height := range []int{1, 5, 24} {
			tl := selectedFrameTimeline()
			total := (&ChatComponent{timeline: &tl, cursor: -1}).countLines(width)
			for cursor := -1; cursor < len(tl); cursor++ {
				c := &ChatComponent{timeline: &tl, maxHeight: height, cursor: cursor}
				for top := 0; top <= max(total-height, 0); top++ {
					c.autoScroll = false
					c.scrollTop = top
					got := c.Render(width)
					want := expectedFrame(tl, width, height, cursor, top)
					if !slices.Equal(got, want) {
						t.Fatalf("width %d height %d cursor %d top %d: frame differs\n got %q\nwant %q",
							width, height, cursor, top, got, want)
					}
				}
				c.autoScroll = true
				got := c.Render(width)
				want := expectedFrame(tl, width, height, cursor, max(total-height, 0))
				if !slices.Equal(got, want) {
					t.Fatalf("width %d height %d cursor %d auto: frame differs", width, height, cursor)
				}
			}
		}
	}
}
