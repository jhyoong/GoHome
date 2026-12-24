package tui

import "slices"

func (m *Model) setFocus(id string) {
	if m.sessions[id] == nil || id == m.focused {
		return
	}
	m.saveView()
	m.showView(id)
}

func (m *Model) saveView() {
	if old, ok := m.sessions[m.focused]; ok {
		old.view = m.chat.ScrollState()
		old.viewCursor = m.cursor
		old.viewSaved = true
	}
}

func (m *Model) showView(id string) {
	next := m.sessions[id]
	m.focused = id
	scroll := chatScroll{Auto: true}
	m.cursor = len(next.Timeline) - 1
	if next.viewSaved {
		scroll = next.view
		m.cursor = next.viewCursor
	}
	m.rebuildViewport()
	m.chat.SetScrollState(scroll)
}

func (m *Model) focusParent() {
	parent, ok := m.childToParent[m.focused]
	if !ok || m.sessions[parent] == nil {
		parent = m.mainID
	}
	m.setFocus(parent)
}

func (m *Model) focusStep(d int) {
	n := len(m.order)
	if n <= 1 {
		return
	}
	idx := max(slices.Index(m.order, m.focused), 0)
	m.setFocus(m.order[(idx+d+n)%n])
}
