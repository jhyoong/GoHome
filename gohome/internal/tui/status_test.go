package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func TestBriefHintsGoAway(t *testing.T) {
	for name, press := range map[string]func(*Model){
		"Press Esc again to cancel":  func(m *Model) { m.StartRunForTest(); pressKey(m, escKey) },
		"Press Ctrl+C again to quit": func(m *Model) { pressKey(m, ctrlCKey) },
	} {
		clock := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
		m := sizedModel(80, 24)
		m.now = func() time.Time { return clock }
		press(m)
		requireView(t, m, name)
		clock = clock.Add(briefHintTime)
		m.Update(hintExpiredMsg{})
		if out := viewText(m); strings.Contains(out, name) {
			t.Errorf("%q is still shown:\n%s", name, out)
		}
	}
}

func TestStatusAfterTheRunEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		pressKey(m, escKey)
		sendEvent(m, "main", agent.EventRunDone)
		if got := m.statusText(); got != "" {
			t.Errorf("status = %q after the run ended, want none", got)
		}
	})
}

func TestResultStaysOverAHint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		submit(m, "steer")
		m.handleClipboardCopy(clipboardCopyMsg{})
		deliverSteer(m, "main", "steer")
		if got := m.statusText(); got != "Copied to clipboard" {
			t.Errorf("status = %q, want the result of the last action", got)
		}
	})
}
