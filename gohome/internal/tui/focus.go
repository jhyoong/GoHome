package tui

// setFocus shows the view of session id. It saves the cursor and scroll
// position of the view being left and restores those of the view shown. A
// view never shown before starts on its last entry, following the bottom.
func (m *Model) setFocus(id string) {
	next, ok := m.sessions[id]
	if !ok || id == m.focused {
		return
	}
	if old, ok := m.sessions[m.focused]; ok {
		old.view = m.chat.ScrollState()
		old.viewCursor = m.cursor
		old.viewSaved = true
	}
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

// focusNext moves focus to the next session in order (wraps around).
func (m *Model) focusNext() {
	if len(m.order) <= 1 {
		return
	}
	idx := m.focusedIndex()
	m.setFocus(m.order[(idx+1)%len(m.order)])
}

// focusPrev moves focus to the previous session in order (wraps around).
func (m *Model) focusPrev() {
	if len(m.order) <= 1 {
		return
	}
	idx := m.focusedIndex()
	m.setFocus(m.order[(idx-1+len(m.order))%len(m.order)])
}

// focusedIndex returns the index of m.focused in m.order, or 0 if not found.
func (m *Model) focusedIndex() int {
	for i, id := range m.order {
		if id == m.focused {
			return i
		}
	}
	return 0
}
