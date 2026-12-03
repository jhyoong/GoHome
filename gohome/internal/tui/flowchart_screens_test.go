package tui_test

import (
	"strings"
	"testing"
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
			view := n.Screen.Build(fcModel(n.Screen.height())).View()
			if !strings.Contains(view, n.Screen.Marker) {
				t.Errorf("view does not contain marker %q:\n%s", n.Screen.Marker, view)
			}
		})
	}
}
