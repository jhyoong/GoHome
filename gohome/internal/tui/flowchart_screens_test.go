package tui_test

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestFlowchartScreens(t *testing.T) {
	nodes, _ := fcAll()
	for _, n := range nodes {
		if n.Screen == nil {
			continue
		}
		t.Run(n.ID, func(t *testing.T) {
			if n.Screen.Marker == "" {
				t.Fatal("screen has no marker")
			}
			view := tui.StripAnsi(n.Screen.Build(fcModel(n.Screen.height())).View().Content)
			if !strings.Contains(view, n.Screen.Marker) {
				t.Errorf("view does not contain marker %q:\n%s", n.Screen.Marker, view)
			}
		})
	}
}

// TestFlowchartResumeTimesStable checks the /resume screen shows the same
// relative times whatever day it runs, so the generated page does not go
// stale by itself.
func TestFlowchartResumeTimesStable(t *testing.T) {
	nodes, _ := fcAll()
	for _, n := range nodes {
		if n.ID != "ui_resume" {
			continue
		}
		view := tui.StripAnsi(n.Screen.Build(fcModel(n.Screen.height())).View().Content)
		for _, want := range []string{"2h ago", "3d ago"} {
			if !strings.Contains(view, want) {
				t.Errorf("resume screen lacks %q:\n%s", want, view)
			}
		}
		return
	}
	t.Fatal("no ui_resume node")
}
