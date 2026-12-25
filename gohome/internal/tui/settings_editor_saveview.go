package tui

import (
	"fmt"
	"slices"
)

type saveView struct {
	list     []string
	changes  []int
	messages []string
	buttons  []string
}

const minSaveList = 3

func (v saveView) lines() []string {
	out := slices.Clone(v.list)
	if len(v.messages) > 0 {
		out = append(append(out, ""), v.messages...)
	}
	return append(append(out, ""), v.buttons...)
}

func (v saveView) minHeight() int {
	return len(v.lines()) - max(len(v.list)-minSaveList, 0)
}

func (v saveView) fit(room, width int, s *scrollState) []string {
	s.max = 0
	all := v.lines()
	if len(all) <= room {
		return all
	}
	tail := all[len(v.list):]
	if len(tail)+minSaveList > room {
		tail = slices.Concat(v.messages, v.buttons)
	}
	if len(tail)+2 <= room {
		return append(scrollLines(v.list, v.changes, room-len(tail), width, s), tail...)
	}
	return append(scrollLines(slices.Concat(v.messages, v.list), nil, room-len(v.buttons), width, s), v.buttons...)
}

func scrollLines(lines []string, changes []int, room, width int, s *scrollState) []string {
	if len(lines) <= room || room < 2 {
		return lines[:min(max(room, 0), len(lines))]
	}
	s.win = room - 1
	s.max = len(lines) - s.win
	s.pos = min(max(s.pos, 0), s.max)
	hidden := func(i int) bool { return i < s.pos || i >= s.pos+s.win }
	what, n := "changes", 0
	for _, i := range changes {
		if hidden(i) {
			n++
		}
	}
	if n == 0 {
		what, n = "lines", len(lines)-s.win
	}
	sign := editorAction.Render(truncLine(fmt.Sprintf("  … %d more %s · PgUp/PgDn scroll", n, what), width))
	return append(slices.Clone(lines[s.pos:s.pos+s.win]), sign)
}
