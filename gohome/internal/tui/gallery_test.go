package tui_test

// TestGallery renders timeline states in full color and writes them to
// docs/design/gallery.html for visual review. It only runs with -gallery:
//
//	go test ./gohome/internal/tui/ -run TestGallery -gallery

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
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
	// build, when set, drives the model after the entries are added.
	build func(*tui.Model) *tui.Model
}

func galleryModel(w, h int, st galleryState) *tui.Model {
	m := newModel(nil)
	m = apply(m, tea.WindowSizeMsg{Width: w, Height: h})
	for _, e := range st.entries {
		m.AddTimelineEntry("main", e)
	}
	if st.build != nil {
		m = st.build(m)
	}
	if st.sel >= 0 {
		// The cursor starts on the first entry; each Down moves it one entry.
		for range st.sel {
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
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
	notice := tui.TimelineEntry{Kind: tui.KindNotice, Text: "Context is 82% full. Consider /new."}
	stats := tui.TimelineEntry{Kind: tui.KindStats, TurnStats: &tui.TurnStatsData{TPS: 42.5, TurnStats: agent.TurnStats{OutputTokens: 812, InputTokens: 14200, CacheReadTokens: 12000, Elapsed: 19 * time.Second}}}
	intro := tui.TimelineEntry{Kind: tui.KindAssistant, Text: "I'll run the tests first."}
	userImages := tui.TimelineEntry{Kind: tui.KindUser, Text: "what is wrong with these?",
		Images: []string{"[image: error.png 800x600]", "[image: photo.jpg 1568x1045] (resized from 4032x2688)"}}
	readImage := gTool("read", `{"path":"docs/shot.png"}`, "Image: docs/shot.png (1568x500, resized from 3136x1000)", "success", 40*time.Millisecond)
	visionNotice := tui.TimelineEntry{Kind: tui.KindNotice, Text: "Vision support not detected for Studio-General. Images may be ignored or rejected."}

	long := []tui.TimelineEntry{user, thinking, intro, shell, failed, edit("success"), reply, stats,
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
		{name: "subagent lines: done, running with tail, waiting, skipped", entries: []tui.TimelineEntry{user}, sel: -1,
			build: func(m *tui.Model) *tui.Model {
				return subagentScene(m, []string{"done", "running", "waiting", "skipped"})
			}},
		{name: "subagent lines: failed, stopped, cancelled", entries: []tui.TimelineEntry{user}, sel: -1,
			build: func(m *tui.Model) *tui.Model { return subagentScene(m, []string{"failed", "stopped", "cancelled"}) }},
		{name: "notice", entries: []tui.TimelineEntry{user, intro, notice}, sel: -1},
		{name: "user prompt with images", entries: []tui.TimelineEntry{userImages, intro}, sel: -1},
		{name: "read tool returning an image", entries: []tui.TimelineEntry{{Kind: tui.KindUser, Text: "what does docs/shot.png show?"}, readImage}, sel: -1},
		{name: "vision notice", entries: []tui.TimelineEntry{visionNotice}, sel: -1},
		{name: "turn stats", entries: []tui.TimelineEntry{user, reply, stats}, sel: -1},
		{name: "selected tool, collapsed", entries: []tui.TimelineEntry{user, intro, shell, reply}, sel: 2},
		{name: "selected tool, expanded", entries: []tui.TimelineEntry{user, intro, shellExp, reply}, sel: 2},
		{name: "approval: shell command, with subagent tabs", entries: []tui.TimelineEntry{user, intro}, height: 30, sel: -1,
			build: func(m *tui.Model) *tui.Model {
				m = subagentScene(m, []string{"done", "running", "waiting"})
				childReq := fcShellReq
				childReq.SessionID = "main-sub-2"
				return fcApproval(fcShellReq, childReq)(m)
			}},
		{name: "approval: edit from a subagent", entries: []tui.TimelineEntry{user, intro}, height: 36, sel: -1,
			build: func(m *tui.Model) *tui.Model {
				m = subagentScene(m, []string{"done", "running"})
				return fcApproval(guard.ApprovalRequest{SessionID: "main-sub-2", Tool: "edit", Input: []byte(previewEditInput)})(m)
			}},
		{name: "approval: editing the rule", entries: []tui.TimelineEntry{user, intro}, sel: -1, build: fcApproval(fcShellReq, fcRunes("e"))},
		{name: "approval: a write that has no rule", entries: []tui.TimelineEntry{user, intro}, sel: -1, build: fcApproval(fcConfigReq)},
		{name: "sudo password", entries: []tui.TimelineEntry{user, intro}, sel: -1, build: fcApproval(fcSudoReq, fcRunes("1"), fcRunes("pw"))},
		{name: "background menu, yolo mode", sel: -1, build: func(m *tui.Model) *tui.Model { return fcBackgroundMenu(m, true) }},
		{name: "question prompt, several questions", entries: []tui.TimelineEntry{user, intro}, sel: -1,
			build: fcQuestion("main", fcQuestions, fcRunes("1"), fcRunes("1"), fcRunes("2"))},
		{name: "answered questions", entries: []tui.TimelineEntry{user, fcQuestionEntry, reply}, sel: -1},
		{name: "long session", entries: long, height: 40, sel: -1},
	}
}

func TestGallery(t *testing.T) {
	if !*galleryFlag {
		t.Skip("run with -gallery to write docs/design/gallery.html")
	}
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>gohome TUI gallery</title>
<style>
` + termCSS + `</style></head><body>
<h1>gohome TUI gallery</h1>
<p>Generated by <code>go test ./gohome/internal/tui/ -run TestGallery -gallery</code>. Do not edit by hand.</p>
`)
	for _, st := range galleryStates() {
		h := cmp.Or(st.height, 24)
		for _, w := range []int{80, 120} {
			m := galleryModel(w, h, st)
			fmt.Fprintf(&sb, "<section><h2>%s · %d cols</h2>\n<pre class=\"term\" style=\"width:%dch\">%s</pre></section>\n",
				htmlEscape(st.name), w, w, ansiToHTML(m.View().Content))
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
