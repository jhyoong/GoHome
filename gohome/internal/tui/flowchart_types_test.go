package tui_test

import (
	"fmt"
	"regexp"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestFlowchartData(t *testing.T) {
	nodes, edges := fcAll()
	for _, p := range validateFlowchart(nodes, edges) {
		t.Error(p)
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

// fcScreen is the TUI screen shown for a flowchart node.
type fcScreen struct {
	Marker string                        // text the rendered 80-col view must contain
	Height int                           // 0 means 24
	Build  func(m *tui.Model) *tui.Model // m is already sized; returns the model in the target state
}

func (s *fcScreen) height() int {
	if s.Height == 0 {
		return 24
	}
	return s.Height
}

// fcNode is one decision or step in the event flow.
type fcNode struct {
	ID     string    // ^[a-z][a-z0-9_]*$, unique
	Area   string    // one of fcAreas
	Label  string    // short plain text
	Anchor string    // "" or "<dir under gohome/>.<decl>", e.g. "internal/guard.(*Guard).check"
	Covers []string  // "<list>:<value>" tokens, e.g. "outcome:allow_once"
	Screen *fcScreen // nil if no TUI screen
}

type fcEdge struct{ From, To, Label string }

// fcAreas is the fixed area order, used for page order.
var fcAreas = []struct{ ID, Title string }{
	{"startup", "Startup"}, {"user_input", "User input"}, {"agent_loop", "Agent loop"},
	{"tool_dispatch", "Tool dispatch"}, {"guard", "Guard"}, {"tui_approval", "TUI approval handling"},
	{"tools", "Tools"}, {"subagents", "Subagents"}, {"session_state", "Session state"},
	{"headless", "Headless mode"},
}

// fcAll returns every node and edge, area functions in a fixed order.
func fcAll() ([]fcNode, []fcEdge) {
	var nodes []fcNode
	var edges []fcEdge
	for _, f := range []func() ([]fcNode, []fcEdge){fcAppNodes, fcAgentNodes, fcGuardNodes, fcSubagentNodes, fcHeadlessNodes} {
		n, e := f()
		nodes = append(nodes, n...)
		edges = append(edges, e...)
	}
	return nodes, edges
}

var fcIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// validateFlowchart returns one message per problem in the data.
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

// fcModel returns a Model sized 80 x h.
func fcModel(h int) *tui.Model {
	return apply(tui.New(nil, ""), tea.WindowSizeMsg{Width: 80, Height: h})
}
