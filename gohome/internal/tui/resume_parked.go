package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// parkNeedsModelMsg is the status shown when a message or /compact is refused
// because the parked run could not start yet.
const parkNeedsModelMsg = "A tool call waits for your approval first. Set up a model with /config, then pick it with /model."

// startParkedRun starts the run that carries on from the parked call, when
// there is one that has not started yet. It is a run like any other, so the
// spinner, a cancel, steering and the queue work. Until it has ended, no other
// request may be sent: the open tool calls would be rejected.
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
	m.spinner.Start("") // the text comes from the activity
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(agent.UserInput{ResumeParked: true}))
}
