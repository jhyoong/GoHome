package tui

import "time"

// SetNowForTest sets the clock used for subagent times.
func (m *Model) SetNowForTest(now func() time.Time) { m.now = now }
