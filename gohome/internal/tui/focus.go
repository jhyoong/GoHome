package tui

import "slices"

// setFocus shows the view of session id. It saves the cursor and scroll
// position of the view being left and restores those of the view shown. A
// view never shown before starts on its last entry, following the bottom.
func (m *Model) setFocus(id string) {
	if m.sessions[id] == nil || id == m.focused {
		return
	}
	m.saveView()
	m.showView(id)
}

// saveView keeps the cursor and scroll position of the focused view in its
// SessionView.
func (m *Model) saveView() {
	if old, ok := m.sessions[m.focused]; ok {
		old.view = m.chat.ScrollState()
		old.viewCursor = m.cursor
		old.viewSaved = true
	}
}

// showView focuses session id and restores its saved cursor and scroll
// position.
func (m *Model) showView(id string) {
	next := m.sessions[id]
	m.focused = id
	scroll := chatScroll{Auto: true}
	m.cursor = len(next.Timeline) - 1
	if next.viewSaved {
		scroll = next.view
		m.cursor = next.viewCursor
	}
	// The new timeline drops the old layout first, so the saved position
	// resolves against this view's layout on the next render.
	m.rebuildViewport()
	m.chat.SetScrollState(scroll)
}

// focusParent shows the parent of the focused child view, or the main view
// when the child has no recorded parent.
func (m *Model) focusParent() {
	parent, ok := m.childToParent[m.focused]
	if !ok || m.sessions[parent] == nil {
		parent = m.mainID
	}
	m.setFocus(parent)
}

// focusStep moves focus d sessions along m.order, wrapping around. The focused
// session counts as index 0 when it is not in m.order.
func (m *Model) focusStep(d int) {
	n := len(m.order)
	if n <= 1 {
		return
	}
	idx := max(slices.Index(m.order, m.focused), 0)
	m.setFocus(m.order[(idx+d+n)%n])
}
