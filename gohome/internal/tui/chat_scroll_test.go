package tui

import (
	"fmt"
	"strings"
	"testing"
)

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
		for i := 1; i < height-1; i++ {
			if got[i] != full[top+i] {
				t.Fatalf("scrollTop %d line %d = %q, want %q", top, i, got[i], full[top+i])
			}
		}
	}
}

func TestScrollInfoFollowsViewport(t *testing.T) {
	c, _ := scrollTestChat(50)
	total := c.countLines(80)
	check := func(name string, want int) {
		t.Helper()
		for _, cursor := range []int{-1, 0, 49} {
			c.SetCursor(cursor)
			if line, all := c.ScrollInfo(80); line != want || all != total {
				t.Errorf("%s, cursor %d: Ln %d/%d, want %d/%d", name, cursor, line, all, want, total)
			}
		}
	}
	check("auto-scroll", total)
	c.DisableAutoScroll(80)
	if c.IsAutoScroll() {
		t.Error("still auto-scrolling after DisableAutoScroll")
	}
	check("end", total)
	c.Scroll(-7, 80)
	check("seven up", total-7)
	c.Scroll(-total, 80)
	check("top", c.maxHeight)
	c.Scroll(2*total, 80)
	check("past the end", total)

	empty := NewChat(&[]TimelineEntry{}, 10)
	empty.SetCursor(0)
	if line, all := empty.ScrollInfo(80); line != 0 || all != 0 {
		t.Errorf("empty chat: Ln %d/%d", line, all)
	}
}

func TestStatusBarLineFollowsScrolling(t *testing.T) {
	m := longView(t, 100, 24)
	for _, id := range []string{"main", "main-sub-1"} {
		m.setFocus(id)
		m.View()
		m.scrollBy(-5)
		m.View()
		total := m.chat.countLines(m.winW)
		if want := fmt.Sprintf("Ln %d/%d", total-5, total); !strings.Contains(m.statusBar(), want) {
			t.Errorf("%s: status bar lacks %q: %q", id, want, StripAnsi(m.statusBar()))
		}
	}
}

func TestScrollNeedsNoFrame(t *testing.T) {
	for _, drawn := range []bool{false, true} {
		c, tl := scrollTestChat(50)
		c.Scroll(-3, 80)
		*tl = (*tl)[:20]
		if stale := c.scrollTop; drawn {
			c.Render(80)
			if c.scrollTop != stale {
				t.Errorf("Render moved the chat from %d to %d", stale, c.scrollTop)
			}
		}
		c.Scroll(-3, 80)
		if want := c.countLines(80) - c.maxHeight - 3; c.scrollTop != want {
			t.Errorf("drawn %v: top line %d, want %d", drawn, c.scrollTop, want)
		}
	}
}
