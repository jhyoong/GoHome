package tui

import (
	"strings"
	"testing"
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

func TestSpinnerRenderCancelHint(t *testing.T) {
	s := NewSpinner()
	s.Start("Working...")
	lines := s.Render(80)
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}
	if got := StripAnsi(lines[0]); !strings.Contains(got, "(Esc Esc to cancel)") {
		t.Errorf("cancel hint missing in %q", got)
	}
}

func TestSpinnerRenderFitsWidth(t *testing.T) {
	s := NewSpinner()
	s.Start("Running shell: " + strings.Repeat("x", 100) + " · 1.0s")
	line := s.Render(40)[0]
	if w := VisualWidth(line); w > 40 {
		t.Errorf("width = %d, want <= 40: %q", w, StripAnsi(line))
	}
}
