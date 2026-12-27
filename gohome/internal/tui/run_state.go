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
	m.run = runIdle
	m.spinner.Stop()
	if strings.HasSuffix(m.statusMsg, stillStoppingMsg) {
		m.statusMsg = ""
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

type unsentMsg struct {
	seq  int
	text string
}

func (m *Model) numberUnsent(text string) unsentMsg {
	m.unsentCount++
	return unsentMsg{m.unsentCount, text}
}

func (m *Model) queueMessage(text string) {
	m.pendingMessages = append(m.pendingMessages, m.numberUnsent(text))
}

func textsOf(unsent []unsentMsg) []string {
	texts := make([]string, len(unsent))
	for i, u := range unsent {
		texts[i] = u.text
	}
	return texts
}

func (m *Model) takeBackSteer(sv *SessionView, agentDone bool) (steer unsentMsg, ok bool) {
	if sv.PendingSteer == "" {
		return unsentMsg{}, false
	}
	ch := m.steerCh
	if sv.Depth > 0 {
		ch = m.childSteerCh
	}
	if inChannel := drainSteer(ch) != ""; !inChannel && !agentDone {
		return unsentMsg{}, false
	}
	steer = unsentMsg{sv.steerSeq, sv.PendingSteer}
	sv.PendingSteer = ""
	return steer, true
}

func (m *Model) returnUnsent(steers ...unsentMsg) bool {
	unsent := append(steers, m.pendingMessages...)
	m.pendingMessages = nil
	slices.SortFunc(unsent, func(a, b unsentMsg) int { return a.seq - b.seq })
	m.restoreToEditor(textsOf(unsent)...)
	return len(unsent) > 0
}
