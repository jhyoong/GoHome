package tui

import (
	"strings"
	"testing"
)

func TestRenderSpinner(t *testing.T) {
	line := StripAnsi(renderSpinner(0, "Running bash...", true, 80))
	if !strings.Contains(line, "Running bash...") || !strings.Contains(line, "(Esc Esc to cancel)") {
		t.Errorf("want the message and the hint in %q", line)
	}
	if renderSpinner(0, "x", true, 80) == renderSpinner(1, "x", true, 80) {
		t.Error("the next frame looks the same")
	}
	m := startRun(t)
	before := m.View().Content
	m.Update(spinnerTickMsg{})
	if m.View().Content == before {
		t.Error("a tick does not move the spinner")
	}
	long := "Running shell: " + strings.Repeat("x", 100) + " · 1.0s"
	if line := renderSpinner(0, long, true, 40); VisualWidth(line) > 40 {
		t.Errorf("width = %d, want <= 40: %q", VisualWidth(line), StripAnsi(line))
	}
}
