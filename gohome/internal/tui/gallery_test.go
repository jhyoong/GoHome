package tui_test

// TestGallery renders timeline states in full color and writes them to
// docs/design/gallery.html for visual review. It only runs with -gallery:
//
//	go test ./gohome/internal/tui/ -run TestGallery -gallery

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/muesli/termenv"
)

var galleryFlag = flag.Bool("gallery", false, "write docs/design/gallery.html")

const galleryOut = "../../../docs/design/gallery.html"

// termCSS styles the page and the rendered terminal views. Shared with the
// flowchart page.
const termCSS = `body { background:#111; color:#ccc; font-family: -apple-system, sans-serif; margin: 24px; }
h1 { font-size: 20px; } h2 { font-size: 14px; font-weight: normal; color:#999; margin: 28px 0 6px; }
pre.term { background:#1a1b1e; color:#d4d4d4; font-family: "SF Mono", Menlo, Consolas, "DejaVu Sans Mono", monospace;
  font-size: 13px; line-height: 1.3; padding: 10px; margin: 0; overflow-x: auto; }
`

type galleryState struct {
	name    string
	height  int
	entries []tui.TimelineEntry
	// select, when >= 0, is the index of the entry to put the cursor on.
	sel int
}

func galleryModel(w, h int, st galleryState) *tui.Model {
	m := tui.New(nil, "")
	m = apply(m, tea.WindowSizeMsg{Width: w, Height: h})
	for _, e := range st.entries {
		m.AddTimelineEntry("main", e)
	}
	if st.sel >= 0 {
		// The first Up puts the cursor on the last entry.
		for i := 0; i < len(st.entries)-st.sel; i++ {
			m = apply(m, tea.KeyMsg{Type: tea.KeyUp})
		}
	}
	return m
}

const (
	gUser      = "fix the failing test in parser_test.go"
	gUserMulti = "fix the failing test in parser_test.go\nthen run the whole suite and tell me if anything else breaks"
	gReply     = "The test passes now. Summary:\n\n- `Parse` returns `nil` for empty input\n- **No other callers** depended on the EOF token"
	gThinking  = "The empty input case probably returns an EOF token.\nI should check how lex handles an empty string before changing Parse."
	gTestOut   = "--- FAIL: TestParseEmpty (0.00s)\n    parser_test.go:42: got 1 token, want 0\nFAIL\nFAIL\texample.com/parser\t0.004s\nok  \texample.com/lexer\t0.002s"
	gDiff      = "40    \n41    func Parse(s string) []Token {\n42  -     return lex(s)\n42  +     if s == \"\" {\n43  +         return nil\n44  +     }\n45  +     return lex(s)\n46    }"
)

func gTool(name, input, result, status string, d time.Duration) tui.TimelineEntry {
	return tui.TimelineEntry{Kind: tui.KindTool, ToolName: name, Text: input, ToolResult: result, Status: status, Duration: d}
}

func galleryStates() []galleryState {
	user := tui.TimelineEntry{Kind: tui.KindUser, Text: gUser}
	reply := tui.TimelineEntry{Kind: tui.KindAssistant, Text: gReply}
	shell := gTool("shell", `{"command":"go test ./parser/"}`, gTestOut, "success", 1200*time.Millisecond)
	shellExp := shell
	shellExp.Expanded = true
	failed := gTool("edit", `{"path":"parser/parser.go","old_string":"x","new_string":"y"}`, "edit: old_string not found in parser/parser.go", "error", 15*time.Millisecond)
	pending := gTool("shell", `{"command":"go test ./..."}`, "", "pending", 0)
	edit := func(status string) tui.TimelineEntry {
		e := gTool("edit", `{"path":"parser/parser.go","old_string":"return lex(s)","new_string":"..."}`, `edit: replaced 1 occurrence(s) in "parser/parser.go"`, status, 20*time.Millisecond)
		if status == "pending" {
			e.ToolResult, e.Duration = "", 0
		}
		e.DiffPreview = gDiff
		return e
	}
	thinking := tui.TimelineEntry{Kind: tui.KindThinking, Text: gThinking}
	thinkingExp := thinking
	thinkingExp.Expanded = true
	sub := gTool("subagent", `{"task":"review the parser change"}`, "The change is correct. No other callers use the EOF token.", "success", 41*time.Second)
	sub.ChildSessionID = "sub-1"
	shadow1 := gTool("read", `{"path":"parser/parser.go"}`, "package parser\n...", "success", 3*time.Millisecond)
	shadow1.Shadow = true
	shadow2 := gTool("shell", `{"command":"grep -rn Parse ."}`, "parser/parser.go:41:func Parse(s string) []Token {\ncmd/main.go:12:\ttoks := parser.Parse(src)", "success", 30*time.Millisecond)
	shadow2.Shadow = true
	notice := tui.TimelineEntry{Kind: tui.KindNotice, Text: "Context is 82% full. Consider /new."}
	stats := tui.TimelineEntry{Kind: tui.KindStats, TurnStats: &tui.TurnStatsData{TPS: 42.5, OutputTokens: 812, InputTokens: 14200, CacheReadTokens: 12000, Elapsed: 19 * time.Second}}
	intro := tui.TimelineEntry{Kind: tui.KindAssistant, Text: "I'll run the tests first."}

	long := []tui.TimelineEntry{user, thinking, intro, shell, failed, edit("success"), sub, shadow1, shadow2, reply, stats,
		{Kind: tui.KindUser, Text: "now run everything"}, pending}

	return []galleryState{
		{name: "user prompt and reply", entries: []tui.TimelineEntry{user, reply}, sel: -1},
		{name: "multi-line user prompt", entries: []tui.TimelineEntry{{Kind: tui.KindUser, Text: gUserMulti}, intro}, sel: -1},
		{name: "thinking collapsed and expanded", entries: []tui.TimelineEntry{user, thinking, intro, thinkingExp}, sel: -1},
		{name: "shell tool collapsed", entries: []tui.TimelineEntry{user, intro, shell}, sel: -1},
		{name: "shell tool expanded", entries: []tui.TimelineEntry{user, intro, shellExp}, sel: -1},
		{name: "failed tool", entries: []tui.TimelineEntry{user, failed}, sel: -1},
		{name: "running tool", entries: []tui.TimelineEntry{user, pending}, sel: -1},
		{name: "edit diff: success, pending, denied", entries: []tui.TimelineEntry{edit("success"), edit("pending"), edit("error")}, height: 40, sel: -1},
		{name: "subagent with shadow calls", entries: []tui.TimelineEntry{user, sub, shadow1, shadow2}, sel: -1},
		{name: "notice", entries: []tui.TimelineEntry{user, intro, notice}, sel: -1},
		{name: "turn stats", entries: []tui.TimelineEntry{user, reply, stats}, sel: -1},
		{name: "selected tool, collapsed", entries: []tui.TimelineEntry{user, intro, shell, reply}, sel: 2},
		{name: "selected tool, expanded", entries: []tui.TimelineEntry{user, intro, shellExp, reply}, sel: 2},
		{name: "long session", entries: long, height: 40, sel: -1},
	}
}

func TestGallery(t *testing.T) {
	if !*galleryFlag {
		t.Skip("run with -gallery to write docs/design/gallery.html")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })

	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>gohome TUI gallery</title>
<style>
` + termCSS + `</style></head><body>
<h1>gohome TUI gallery</h1>
<p>Generated by <code>go test ./gohome/internal/tui/ -run TestGallery -gallery</code>. Do not edit by hand.</p>
`)
	for _, st := range galleryStates() {
		h := st.height
		if h == 0 {
			h = 24
		}
		for _, w := range []int{80, 120} {
			m := galleryModel(w, h, st)
			fmt.Fprintf(&sb, "<section><h2>%s · %d cols</h2>\n<pre class=\"term\" style=\"width:%dch\">%s</pre></section>\n",
				htmlEscape(st.name), w, w, ansiToHTML(m.View()))
		}
	}
	sb.WriteString("</body></html>\n")

	if err := os.MkdirAll(filepath.Dir(galleryOut), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(galleryOut, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
