package tui

import (
	"slices"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestViewer_CompactionKeepsCursorOnARepeatedMessage(t *testing.T) {
	h := longHistory(40)
	h[25], h[35] = textMsg(common.RoleUser, "continue"), textMsg(common.RoleUser, "continue")
	summary := textMsg(common.RoleUser, "summary")
	for name, c := range map[string]struct {
		next         []common.Message
		cursor, want int
	}{
		"second":                   {append([]common.Message{summary}, h[20:]...), 35, 16},
		"first":                    {append([]common.Message{summary}, h[20:]...), 25, 6},
		"second, with new entries": {append(append([]common.Message{summary}, h[20:]...), longHistory(3)...), 35, 16},
	} {
		t.Run(name, func(t *testing.T) {
			m, run := viewerModel(t, runningStatus(slices.Clone(h)))
			m.cursor = c.cursor
			poll(t, m, run, changed(c.next))
			if m.cursor != c.want {
				t.Errorf("cursor on entry %d, want %d", m.cursor, c.want)
			}
		})
	}
}

func TestViewer_ReloadKeepsTheBlankLineAtTheTop(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(30)))
	m.View()
	pressKey(m, pgUpKey)
	pressKey(m, pgUpKey)
	for range 2 {
		m.scrollBy(-1)
		m.View()
		top := m.chat.scrollTop
		child := m.getOrCreateSession("other", 1)
		child.Timeline = []TimelineEntry{{Kind: KindUser, Text: "x"}}
		m.setFocus("other")
		m.setFocus(m.mainID)
		m.View()
		if m.chat.scrollTop != top {
			t.Errorf("after a change of the view: top line %d, want %d", m.chat.scrollTop, top)
		}
		poll(t, m, run, changed(longHistory(31)))
		m.View()
		if m.chat.scrollTop != top {
			t.Errorf("after a reload: top line %d, want %d", m.chat.scrollTop, top)
		}
	}
}
