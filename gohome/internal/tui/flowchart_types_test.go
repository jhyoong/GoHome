package tui_test

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestFlowchartData(t *testing.T) {
	nodes, edges := fcAll()
	for _, p := range validateFlowchart(nodes, edges) {
		t.Error(p)
	}
}

func TestFlowchartNodesHaveEdges(t *testing.T) {
	nodes, edges := fcAll()
	linked := map[string]bool{}
	for _, e := range edges {
		linked[e.From], linked[e.To] = true, true
	}
	for _, n := range nodes {
		if !linked[n.ID] {
			t.Errorf("node %s has no arrow", n.ID)
		}
	}
}

func TestFlowchartDataRejects(t *testing.T) {
	nodes := []fcNode{
		{ID: "a", Area: "guard", Label: "A"},
		{ID: "a", Area: "guard", Label: "A again"},
		{ID: "Bad-ID", Area: "guard", Label: "bad id"},
		{ID: "c", Area: "nowhere", Label: "C"},
	}
	edges := []fcEdge{{From: "a", To: "missing"}}
	got := validateFlowchart(nodes, edges)
	if len(got) != 4 {
		t.Fatalf("got %d problems, want 4: %q", len(got), got)
	}
}

type fcScreen struct {
	Marker string
	Height int
	Build  scene
}

func (s *fcScreen) height() int {
	return cmp.Or(s.Height, 24)
}

type fcNode struct {
	ID     string
	Area   string
	Label  string
	Anchor string
	Covers []string
	Screen *fcScreen
}

type fcEdge struct{ From, To, Label string }

var fcAreas = []struct{ ID, Title string }{
	{"startup", "Startup"}, {"user_input", "User input"}, {"agent_loop", "Agent loop"},
	{"tool_dispatch", "Tool dispatch"}, {"guard", "Guard"}, {"tui_approval", "TUI approval handling"},
	{"tools", "Tools"}, {"subagents", "Subagents"}, {"session_state", "Session state"},
	{"headless", "Headless mode"},
}

func fcAll() ([]fcNode, []fcEdge) {
	var nodes []fcNode
	var edges []fcEdge
	for _, f := range []func() ([]fcNode, []fcEdge){fcAppNodes, fcAgentNodes, fcGuardNodes, fcSubagentNodes, fcHeadlessNodes} {
		n, e := f()
		nodes = append(nodes, n...)
		edges = append(edges, e...)
	}
	for _, f := range fcFans {
		for _, n := range nodes {
			for _, c := range n.Covers {
				if v, ok := strings.CutPrefix(c, f.list+":"); ok {
					if f.list == "slash" {
						v = ""
					}
					edges = append(edges, fcEdge{f.from, n.ID, v})
				}
			}
		}
	}
	return nodes, edges
}

var fcFans = []struct{ from, list string }{
	{"ui_slash", "slash"}, {"t_events", "llm-event"}, {"d_exec", "tool"},
	{"hl_approval", "policy"}, {"b_req", "background-policy"},
}

var fcIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func validateFlowchart(nodes []fcNode, edges []fcEdge) []string {
	var probs []string
	areas := map[string]bool{}
	for _, a := range fcAreas {
		areas[a.ID] = true
	}
	ids := map[string]bool{}
	for _, n := range nodes {
		if !fcIDPattern.MatchString(n.ID) {
			probs = append(probs, fmt.Sprintf("node %q: bad id", n.ID))
		}
		if ids[n.ID] {
			probs = append(probs, fmt.Sprintf("node %q: duplicate id", n.ID))
		}
		ids[n.ID] = true
		if !areas[n.Area] {
			probs = append(probs, fmt.Sprintf("node %q: unknown area %q", n.ID, n.Area))
		}
		if n.Label == "" {
			probs = append(probs, fmt.Sprintf("node %q: empty label", n.ID))
		}
	}
	for _, e := range edges {
		for _, id := range []string{e.From, e.To} {
			if !ids[id] {
				probs = append(probs, fmt.Sprintf("edge %s -> %s: unknown node %q", e.From, e.To, id))
			}
		}
	}
	return probs
}
