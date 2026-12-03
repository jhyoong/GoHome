package tui_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/muesli/termenv"
)

func TestMermaidLabelEscaping(t *testing.T) {
	got := mermaidLabel(`a "b" <c> (*G).f [x] {y} |z|`)
	for _, raw := range []string{`"`, "<", ">", "|", "[", "]", "{", "}", "(", ")"} {
		if strings.Contains(got, raw) {
			t.Errorf("mermaidLabel left raw %q in %q", raw, got)
		}
	}
	for _, code := range []string{"#quot;", "#lt;", "#gt;", "#124;", "#91;", "#93;", "#123;", "#125;", "#40;", "#41;"} {
		if !strings.Contains(got, code) {
			t.Errorf("mermaidLabel output %q lacks %q", got, code)
		}
	}
}

func TestAreaMermaidCrossEdge(t *testing.T) {
	nodes := []fcNode{
		{ID: "a1", Area: "guard", Label: "A one", Anchor: "internal/guard.(*Guard).check",
			Screen: &fcScreen{Marker: "x", Build: func(m *tui.Model) *tui.Model { return m }}},
		{ID: "b1", Area: "tools", Label: "B one"},
	}
	edges := []fcEdge{{From: "a1", To: "b1", Label: "allow"}, {From: "b1", To: "a1", Label: "back"}}
	got := areaMermaid("guard", nodes, edges)
	for _, want := range []string{
		`click a1 "#screen-a1"`,
		`a1 -->|allow| b1__to`,
		`click b1__to "#area-tools"`,
		`b1__from -->|back| a1`,
		`click b1__from "#area-tools"`,
		"<br/><small>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("areaMermaid output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(areaMermaid("tools", nodes, edges), "click b1 ") {
		t.Error("node without a screen must not be clickable")
	}
}

func TestFlowchartDeterministic(t *testing.T) {
	nodes, edges := fcAll()
	first, second := flowchartHTML(nodes, edges), flowchartHTML(nodes, edges)
	if first != second {
		t.Error("flowchartHTML output differs between runs")
	}
}

func TestFlowchartHTMLStructure(t *testing.T) {
	nodes, edges := fcAll()
	got := flowchartHTML(nodes, edges)
	wants := []string{
		"https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.esm.min.mjs",
		"securityLevel: 'loose'",
		`id="overview"`,
	}
	for _, a := range fcAreas {
		wants = append(wants, `id="area-`+a.ID+`"`)
	}
	for _, n := range nodes {
		if n.Screen != nil {
			wants = append(wants, `id="screen-`+n.ID+`"`)
		}
	}
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("flowchartHTML lacks %q", w)
		}
	}
}

var flowchartFlag = flag.Bool("flowchart", false, "write docs/design/flowchart.html")

const flowchartOut = "../../../docs/design/flowchart.html"

const mermaidURL = "https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.esm.min.mjs"

// TestFlowchart writes docs/design/flowchart.html. It only runs with -flowchart:
//
//	go test ./gohome/internal/tui/ -run TestFlowchart -flowchart
func TestFlowchart(t *testing.T) {
	if !*flowchartFlag {
		t.Skip("run with -flowchart to write docs/design/flowchart.html")
	}
	nodes, edges := fcAll()
	if err := os.MkdirAll(filepath.Dir(flowchartOut), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flowchartOut, []byte(flowchartHTML(nodes, edges)), 0o644); err != nil {
		t.Fatal(err)
	}
}

var mermaidEscaper = strings.NewReplacer(
	"#", "#35;", "&", "#38;", `"`, "#quot;", "<", "#lt;", ">", "#gt;", "|", "#124;",
	"[", "#91;", "]", "#93;", "{", "#123;", "}", "#125;", "(", "#40;", ")", "#41;", "\n", " ",
)

// mermaidLabel escapes s for use inside a quoted Mermaid label.
func mermaidLabel(s string) string { return mermaidEscaper.Replace(s) }

func fcAreaTitle(id string) string {
	for _, a := range fcAreas {
		if a.ID == id {
			return a.Title
		}
	}
	return id
}

const mermaidClasses = `  classDef hasScreen stroke:#5fafff,stroke-width:2px
  classDef ext stroke-dasharray:4 3,color:#999
`

// overviewMermaid draws one node per area, with an edge wherever a flowchart
// edge crosses between two areas.
func overviewMermaid(nodes []fcNode, edges []fcEdge) string {
	area := map[string]string{}
	for _, n := range nodes {
		area[n.ID] = n.Area
	}
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	for _, a := range fcAreas {
		fmt.Fprintf(&sb, "  area_%s[\"%s\"]\n  click area_%s \"#area-%s\"\n", a.ID, mermaidLabel(a.Title), a.ID, a.ID)
	}
	seen := map[string]bool{}
	for _, e := range edges {
		from, to := area[e.From], area[e.To]
		key := from + ">" + to
		if from == "" || to == "" || from == to || seen[key] {
			continue
		}
		seen[key] = true
		fmt.Fprintf(&sb, "  area_%s --> area_%s\n", from, to)
	}
	return sb.String()
}

// areaMermaid draws the nodes of one area. Edges to or from other areas end
// at a stub node that links to that area's section.
func areaMermaid(area string, nodes []fcNode, edges []fcEdge) string {
	byID := map[string]fcNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	sb.WriteString(mermaidClasses)
	for _, n := range nodes {
		if n.Area != area {
			continue
		}
		label := mermaidLabel(n.Label)
		if n.Anchor != "" {
			label += "<br/><small>" + mermaidLabel(n.Anchor) + "</small>"
		}
		fmt.Fprintf(&sb, "  %s[\"%s\"]\n", n.ID, label)
		if n.Screen != nil {
			fmt.Fprintf(&sb, "  click %s \"#screen-%s\"\n  class %s hasScreen\n", n.ID, n.ID, n.ID)
		}
	}
	stubs := map[string]bool{}
	stub := func(n fcNode, suffix, text string) string {
		id := n.ID + suffix
		if !stubs[id] {
			stubs[id] = true
			fmt.Fprintf(&sb, "  %s[\"%s\"]\n  click %s \"#area-%s\"\n  class %s ext\n", id, mermaidLabel(text), id, n.Area, id)
		}
		return id
	}
	for _, e := range edges {
		from, to := byID[e.From], byID[e.To]
		if from.Area != area && to.Area != area {
			continue
		}
		fromID, toID := from.ID, to.ID
		if from.Area != area {
			fromID = stub(from, "__from", fcAreaTitle(from.Area)+": "+from.Label+" ->")
		}
		if to.Area != area {
			toID = stub(to, "__to", "-> "+fcAreaTitle(to.Area)+": "+to.Label)
		}
		if e.Label != "" {
			fmt.Fprintf(&sb, "  %s -->|%s| %s\n", fromID, mermaidLabel(e.Label), toID)
		} else {
			fmt.Fprintf(&sb, "  %s --> %s\n", fromID, toID)
		}
	}
	return sb.String()
}

// flowchartHTML renders the whole page: overview, one diagram per area, then
// every screen in full color.
func flowchartHTML(nodes []fcNode, edges []fcEdge) string {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)

	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>gohome event flow</title>
<style>
` + termCSS + `pre.mermaid { background:#1a1b1e; padding: 10px; overflow-x: auto; }
a { color:#5fafff; }
</style>
<script type="module">
import mermaid from '` + mermaidURL + `';
mermaid.initialize({ startOnLoad: true, securityLevel: 'loose', theme: 'dark', flowchart: { htmlLabels: true } });
</script></head><body>
<h1>gohome event flow</h1>
<p>Generated by <code>go test ./gohome/internal/tui/ -run TestFlowchart -flowchart</code>. Do not edit by hand.</p>
<p>Click an area to open it. In an area, nodes with a blue border open a TUI screen; dashed nodes open another area.</p>
`)
	fmt.Fprintf(&sb, "<section id=\"overview\"><h2>Overview</h2>\n<pre class=\"mermaid\">%s</pre></section>\n",
		htmlEscape(overviewMermaid(nodes, edges)))
	for _, a := range fcAreas {
		fmt.Fprintf(&sb, "<section id=\"area-%s\"><h2>%s</h2>\n<p><a href=\"#overview\">back to overview</a></p>\n<pre class=\"mermaid\">%s</pre></section>\n",
			a.ID, htmlEscape(a.Title), htmlEscape(areaMermaid(a.ID, nodes, edges)))
	}
	for _, n := range nodes {
		if n.Screen == nil {
			continue
		}
		view := n.Screen.Build(fcModel(n.Screen.height())).View()
		anchor := ""
		if n.Anchor != "" {
			anchor = " · <code>" + htmlEscape(n.Anchor) + "</code>"
		}
		fmt.Fprintf(&sb, "<section id=\"screen-%s\"><h2>%s</h2>\n<p>%s%s · <a href=\"#area-%s\">back to %s</a></p>\n<pre class=\"term\" style=\"width:80ch\">%s</pre></section>\n",
			n.ID, htmlEscape(n.Label), htmlEscape(fcAreaTitle(n.Area)), anchor, n.Area, htmlEscape(fcAreaTitle(n.Area)), ansiToHTML(view))
	}
	sb.WriteString("</body></html>\n")
	return sb.String()
}
