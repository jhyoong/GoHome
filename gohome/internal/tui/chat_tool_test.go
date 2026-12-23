package tui

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// stripAll returns lines without ANSI escape codes.
func stripAll(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = StripAnsi(l)
	}
	return out
}

const fiveLines = "l1\nl2\nl3\nl4\nl5"

func TestChat_ToolHeader(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"go test ./parser/"}`,
		ToolResult: "ok", Status: "success", Duration: 1200 * time.Millisecond}
	lines := stripAll(renderOne(e, 80))
	if lines[0] != "  ● shell go test ./parser/ · "+formatDuration(1200*time.Millisecond) {
		t.Errorf("header = %q", lines[0])
	}
}

func TestChat_ToolCollapsedGutter(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: fiveLines, Status: "success"}
	lines := stripAll(renderOne(e, 80))
	want := []string{"    │ l3", "    │ l4", "    │ l5", "    └ +2 earlier lines (enter to expand)"}
	if len(lines) != 5 {
		t.Fatalf("got %d lines: %q", len(lines), lines)
	}
	for i, w := range want {
		if lines[i+1] != w {
			t.Errorf("line %d = %q, want %q", i+1, lines[i+1], w)
		}
	}
}

func TestChat_ToolSingleLineResult(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"echo hi"}`, ToolResult: "hi", Status: "success"}
	lines := stripAll(renderOne(e, 80))
	if len(lines) != 2 || lines[1] != "    └ hi" {
		t.Errorf("got %q", lines)
	}
}

func TestChat_ToolExpanded(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: fiveLines, Status: "success", Expanded: true}
	lines := stripAll(renderOne(e, 80))
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "    │ args: ") || !strings.Contains(joined, "    │ result:") || !strings.Contains(joined, "    │   l1") {
		t.Errorf("expanded body missing parts:\n%s", joined)
	}
	if lines[len(lines)-1] != "    └ enter to collapse" {
		t.Errorf("last line = %q", lines[len(lines)-1])
	}
}

func TestChat_ToolError(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "edit", Text: `{"path":"a.go"}`, ToolResult: "old_string not found", Status: "error"}
	lines := renderOne(e, 80)
	if !strings.Contains(lines[0], tlTheme.ErrMarker.Render(markerDot)) {
		t.Errorf("header lacks error marker: %q", lines[0])
	}
	plain := strings.Join(stripAll(lines), "\n")
	if !strings.Contains(plain, "    └ old_string not found") || strings.Contains(plain, "-> ERROR") {
		t.Errorf("error body = %q", plain)
	}
}

func TestChat_PendingToolNoOutput(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"go test ./..."}`, Status: "pending"}
	lines := stripAll(renderOne(e, 80))
	if !strings.HasPrefix(lines[0], "  ● shell go test ./...") {
		t.Errorf("header = %q", lines[0])
	}
	if len(lines) != 2 || lines[1] != "    └ running" {
		t.Errorf("got %q", lines)
	}
}

const testDiff = "1    a\n2  - old\n2  + new\n3    b"

func TestChat_EditDiffInGutter(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "edit", Text: `{"path":"a.go"}`, ToolResult: "edit: replaced 1", Status: "success",
		DiffPreview: testDiff, Duration: 20 * time.Millisecond}
	lines := stripAll(renderOne(e, 80))
	if !strings.HasSuffix(lines[0], "+1 -1 · "+formatDuration(20*time.Millisecond)) {
		t.Errorf("header = %q", lines[0])
	}
	joined := strings.Join(lines, "\n")
	if strings.ContainsAny(joined, "╭╰") {
		t.Errorf("diff still boxed:\n%s", joined)
	}
	if !strings.Contains(joined, "    │ 2  - old") || !strings.Contains(joined, "    │ 2  + new") {
		t.Errorf("diff not in gutter:\n%s", joined)
	}
	if !strings.HasPrefix(lines[len(lines)-1], "    └ ") {
		t.Errorf("last line = %q", lines[len(lines)-1])
	}
}

func TestRenderDiffLines_Tints(t *testing.T) {
	del, _, _ := strings.Cut(tlTheme.DiffDel.Render("x"), "x")
	out := renderDiffLines(generateEditDiff("x  - y\nold\n", "old", "new"), 40)
	for _, l := range out {
		p := StripAnsi(l)
		if strings.Contains(p, "x  - y") && strings.Contains(l, del) {
			t.Errorf("context line tinted as removed: %q", l)
		}
		if strings.Contains(p, "- old") && !strings.Contains(l, del) {
			t.Errorf("removed line not tinted: %q", l)
		}
	}
}

func TestDiffCounts(t *testing.T) {
	if a, d := diffCounts(testDiff); a != 1 || d != 1 {
		t.Errorf("diffCounts = %d, %d", a, d)
	}
}

func TestChat_SubagentEntryIsOneLine(t *testing.T) {
	e := TimelineEntry{Kind: KindTool, ToolName: "subagent", Text: `{"task":"review"}`, ToolResult: "done", Status: "success", ChildSessionID: "sub-1",
		Subagent: &subagentInfo{State: stateDone, Task: "review", Tools: 2}}
	lines := stripAll(renderOne(e, 80))
	if len(lines) != 1 || lines[0] != "  ✓ subagent  review  done · 2 tools" {
		t.Errorf("lines = %q", lines)
	}
	if j := strings.Join(lines, "\n"); strings.Contains(j, "ctrl+→") || strings.Contains(j, "sub-1") {
		t.Errorf("old hint or session ID shown: %q", j)
	}
}

func TestChat_ToolTinyWidth(t *testing.T) {
	entries := []TimelineEntry{
		{Kind: KindTool, ToolName: "shell", Text: `{"command":"go test ./..."}`, ToolResult: fiveLines, Status: "success"},
		{Kind: KindTool, ToolName: "edit", Text: `{"path":"a.go"}`, ToolResult: "ok", Status: "success", DiffPreview: testDiff},
		{Kind: KindTool, ToolName: "read", Text: `{"path":"a.go"}`, ToolResult: "x\ny", Status: "success"},
	}
	for w := 5; w <= 10; w++ {
		for _, e := range entries {
			for _, l := range renderOne(e, w) {
				if vw := VisualWidth(StripAnsi(l)); vw > w {
					t.Errorf("width %d: line %q is %d wide", w, StripAnsi(l), vw)
				}
			}
		}
	}
}

func TestChat_CountLinesMatchesRenderWithTools(t *testing.T) {
	tl := append(mixedTimeline(),
		TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: fiveLines, Status: "success"},
		TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: fiveLines, Status: "success", Expanded: true},
		TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, Status: "pending"},
		TimelineEntry{Kind: KindTool, ToolName: "edit", Text: `{"path":"a.go"}`, Status: "success", DiffPreview: testDiff},
		TimelineEntry{Kind: KindTool, ToolName: "read", Text: `{"path":"a.go"}`, ToolResult: "x\ny", Status: "success"},
	)
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 0, cursor: -1}
	if got, want := c.countLines(80), len(c.Render(80)); got != want {
		t.Errorf("countLines = %d, len(Render) = %d", got, want)
	}
}

func TestPreviewKeepsIndent(t *testing.T) {
	res := "func main() {\n\tprintln(\"new\")\n}"
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"cat main.go"}`, ToolResult: res, Status: "success"}
	want := "    println(\"new\")"
	if got := strings.Join(stripAll(renderOne(e, 80)), "\n"); !strings.Contains(got, want) {
		t.Errorf("collapsed lost indent:\n%s", got)
	}
	e.Expanded = true
	if got := strings.Join(stripAll(renderOne(e, 80)), "\n"); !strings.Contains(got, want) {
		t.Errorf("expanded lost indent:\n%s", got)
	}
}

func TestWrapKeepIndentWraps(t *testing.T) {
	for _, l := range wrapKeepIndent("    "+strings.Repeat("word ", 20), 20) {
		if VisualWidth(l) > 20 {
			t.Errorf("line too wide: %q", l)
		}
	}
}

func TestCapToolOutput(t *testing.T) {
	small := strings.Repeat("x", 1024)
	if capToolOutput(small) != small {
		t.Error("small input changed")
	}
	var sb strings.Builder
	for sb.Len() < 200*1024 {
		sb.WriteString("line of output ")
		sb.WriteString(strings.Repeat("y", sb.Len()%37))
		sb.WriteString("\n")
	}
	in := sb.String()
	out := capToolOutput(in)
	if len(out) > maxDisplayToolOutput+100 {
		t.Errorf("len = %d", len(out))
	}
	half := maxDisplayToolOutput / 2
	if !strings.HasPrefix(out, in[:half]) || !strings.HasSuffix(out, in[len(in)-half:]) {
		t.Error("head or tail not kept")
	}
	if !strings.Contains(out, "bytes not shown") {
		t.Error("no marker")
	}
}

func TestCapToolOutputKeepsValidUTF8(t *testing.T) {
	for off := 0; off < 4; off++ {
		in := strings.Repeat("a", off) + strings.Repeat("世", 100*1024/3)
		if out := capToolOutput(in); !utf8.ValidString(out) {
			t.Errorf("offset %d: invalid UTF-8", off)
		}
	}
}

// TestQuestionEntry checks that a question entry shows what was asked and
// every answer, without expanding.
func TestQuestionEntry(t *testing.T) {
	one := `{"questions":[{"label":"DB","question":"Which database?"}]}`
	three := `{"questions":[{"label":"A","question":"a?"},{"label":"B","question":"b?"},{"label":"C","question":"c?"}]}`
	entry := func(in, result string) TimelineEntry {
		return TimelineEntry{Kind: KindTool, ToolName: "question", Text: in, ToolResult: result, Status: "success"}
	}

	lines := stripAll(renderOne(entry(three, "A: 1\nB: 2\nC: 3\nD: 4"), 80))
	want := []string{"  ● question 3 questions", "    │ A: 1", "    │ B: 2", "    │ C: 3", "    └ D: 4"}
	if !slices.Equal(lines, want) {
		t.Errorf("got  %q\nwant %q", lines, want)
	}

	lines = stripAll(renderOne(entry(one, "DB: "+strings.Repeat("word ", 30)+"end"), 40))
	if lines[0] != "  ● question Which database?" {
		t.Errorf("header = %q", lines[0])
	}
	if text := strings.Join(lines, "\n"); strings.Count(text, "word") != 30 || !strings.Contains(text, "end") {
		t.Errorf("the answer is cut:\n%s", text)
	}

	broken := `{"questions":[{"label":"DB","question":"Which database?\nPick one."}]}`
	if lines = stripAll(renderOne(entry(broken, "DB: x"), 80)); lines[0] != "  ● question Which database? Pick one." {
		t.Errorf("line break: header = %q", lines[0])
	}
	if lines = stripAll(renderOne(entry(`{"questions":"x"}`, "question: bad"), 80)); lines[0] != `  ● question {"questions":"x"}` {
		t.Errorf("invalid input: header = %q", lines[0])
	}
}
