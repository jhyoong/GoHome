package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const briefHintTime = 2 * time.Second

type hintKind int

const (
	hintBrief hintKind = iota
	hintSteer
	hintStopping
)

type statusHint struct {
	kind  hintKind
	text  string
	until time.Time
}

type hintExpiredMsg struct{}

func (m *Model) showHint(kind hintKind, text string) {
	m.statusMsg = ""
	m.hint = statusHint{kind: kind, text: text}
}

func (m *Model) showBriefHint(text string) tea.Cmd {
	m.showHint(hintBrief, text)
	m.hint.until = m.now().Add(briefHintTime)
	return tea.Tick(briefHintTime, func(time.Time) tea.Msg { return hintExpiredMsg{} })
}

func (m *Model) dropHint(kind hintKind) {
	if m.hint.kind == kind {
		m.hint = statusHint{}
	}
}

func (m *Model) statusText() string {
	if m.statusMsg != "" {
		return m.statusMsg
	}
	if m.hint.kind == hintBrief && !m.now().Before(m.hint.until) {
		return ""
	}
	return m.hint.text
}
