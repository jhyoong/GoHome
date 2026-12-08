package tui_test

import "testing"

func TestViewUsesAltScreen(t *testing.T) {
	if !newSized().View().AltScreen {
		t.Error("sized frame must use the alt screen")
	}
	m := newModel(nil)
	if got := m.View().Content; got != "gohome" {
		t.Fatalf("zero-size frame = %q, want gohome", got)
	}
	if !m.View().AltScreen {
		t.Error("zero-size frame must use the alt screen")
	}
}
