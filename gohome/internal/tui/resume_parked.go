package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

const parkNeedsModelMsg = "A tool call waits for you first. Set up a model with /config, then pick it with /model."

func (m *Model) startParkedRun() tea.Cmd {
	if !m.parkPending || m.modelMissing || m.activeModal != nil {
		return nil
	}
	m.parkPending = false
	m.guardNextPrompt = true
	sv := m.mainSession()
	sv.InFlight = true
	m.mainRuns++
	sv.activity.start("Processing", m.now())
	m.spinner.Start("")
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(agent.UserInput{ResumeParked: true}))
}
