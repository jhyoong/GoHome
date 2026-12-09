package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// An inactive spinner, before Start or after Stop, renders nothing.
func TestSpinnerRenderInactive(t *testing.T) {
	s := NewSpinner()
	if lines := s.Render(80); len(lines) != 0 {
		t.Errorf("inactive spinner should render 0 lines, got %d", len(lines))
	}
	s.Start("Thinking...")
	s.Stop()
	if lines := s.Render(80); len(lines) != 0 {
		t.Errorf("stopped spinner should render 0 lines, got %d", len(lines))
	}
}

func TestSpinnerRenderActive(t *testing.T) {
	s := NewSpinner()
	s.Start("Thinking...")
	lines := s.Render(80)
	if len(lines) != 1 {
		t.Fatalf("active spinner should render 1 line, got %d", len(lines))
	}
	if plain := StripAnsi(lines[0]); plain == "" {
		t.Error("spinner line should not be empty")
	}

	s.SetMessage("Running bash...")
	if plain := StripAnsi(s.Render(80)[0]); !strings.Contains(plain, "Running bash...") {
		t.Errorf("expected message 'Running bash...' in %q", plain)
	}
}

func TestSpinnerTick(t *testing.T) {
	s := NewSpinner()
	s.Start("Working...")
	first := s.Render(80)[0]
	s.Tick()
	second := s.Render(80)[0]
	if first == second {
		t.Error("spinner should change after tick")
	}
}

// Esc calls onCancel when it is set. Other keys do not, and Esc without a
// callback does nothing.
func TestSpinnerHandleInput(t *testing.T) {
	for _, c := range []struct {
		name      string
		key       tea.KeyPressMsg
		hasCancel bool
		want      bool
	}{
		{"esc calls cancel", tea.KeyPressMsg{Code: tea.KeyEsc}, true, true},
		{"esc without callback is a no-op", tea.KeyPressMsg{Code: tea.KeyEsc}, false, false},
		{"other keys are ignored", tea.KeyPressMsg{Code: tea.KeyEnter}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := NewSpinner()
			s.Start("Working...")
			called := false
			if c.hasCancel {
				s.SetOnCancel(func() { called = true })
			}
			s.HandleInput(c.key)
			if called != c.want {
				t.Errorf("onCancel called = %v, want %v", called, c.want)
			}
		})
	}
}

func TestSpinnerRenderCancelHint(t *testing.T) {
	for _, hasCancel := range []bool{true, false} {
		s := NewSpinner()
		s.Start("Working...")
		if hasCancel {
			s.SetOnCancel(func() {})
		}
		lines := s.Render(80)
		if len(lines) != 1 {
			t.Fatalf("hasCancel=%v: expected 1 line, got %d", hasCancel, len(lines))
		}
		if got := strings.Contains(StripAnsi(lines[0]), "(Esc Esc to cancel)"); got != hasCancel {
			t.Errorf("hasCancel=%v: cancel hint shown = %v in %q", hasCancel, got, StripAnsi(lines[0]))
		}
	}
}

func TestSpinnerRenderFitsWidth(t *testing.T) {
	s := NewSpinner()
	s.Start("Running shell: " + strings.Repeat("x", 100) + " · 1.0s")
	s.SetOnCancel(func() {})
	line := s.Render(40)[0]
	if w := VisualWidth(line); w > 40 {
		t.Errorf("width = %d, want <= 40: %q", w, StripAnsi(line))
	}
}
