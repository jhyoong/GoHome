package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

type runState int

const (
	runIdle runState = iota
	runRunning
	runStopping
)

const stillStoppingMsg = "the run is still stopping"

func (m *Model) runActive() bool { return m.run != runIdle }

func (m *Model) startRun(in agent.UserInput) tea.Cmd {
	m.run = runRunning
	m.mainRuns++
	m.spinner.Start("")
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(in))
}

func (m *Model) stopRun() {
	m.run = runStopping
	m.spinner.Stop()
	m.lastSend.in.Cancel.Store(true)
	if m.slashCB.CancelSession != nil {
		m.slashCB.CancelSession()
	}
}

func (m *Model) endRun() {
	m.mainRuns = max(m.mainRuns-1, 0)
	if m.mainRuns == 0 {
		m.run = runIdle
		m.spinner.Stop()
		if strings.HasSuffix(m.statusMsg, stillStoppingMsg) {
			m.statusMsg = ""
		}
	}
}

func (m *Model) refusedByRun(cmd, whileRunning string) bool {
	switch m.run {
	case runRunning:
		m.statusMsg = cmd + ": " + whileRunning
	case runStopping:
		m.statusMsg = cmd + ": " + stillStoppingMsg
	}
	return m.runActive()
}

func (m *Model) returnUnsent(steered ...*SessionView) bool {
	slices.SortFunc(steered, func(a, b *SessionView) int { return a.steerSeq - b.steerSeq })
	var texts []string
	for i := range len(m.pendingMessages) + 1 {
		for _, sv := range steered {
			if sv.queuedBefore == i {
				texts = append(texts, sv.PendingSteer)
				sv.PendingSteer = ""
			}
		}
		if i < len(m.pendingMessages) {
			texts = append(texts, m.pendingMessages[i])
		}
	}
	m.cutQueue(0)
	m.restoreToEditor(texts...)
	return len(texts) > 0
}

func (m *Model) cutQueue(n int) {
	m.pendingMessages = slices.Delete(m.pendingMessages, n, len(m.pendingMessages))
	for _, sv := range m.sessions {
		sv.queuedBefore = min(sv.queuedBefore, n)
	}
}
