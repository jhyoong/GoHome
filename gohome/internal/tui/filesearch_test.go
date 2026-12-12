package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScoreResults(t *testing.T) {
	for _, c := range []struct {
		name  string
		query string
		paths []string
		want  string // the best match; empty means it is not checked
		count int    // at least this many results; 0 means no results at all
	}{
		{"exact filename", "main.go", []string{"cmd/main.go", "internal/tui/model.go", "main.go"}, "main.go", 1},
		{"filename starts with the query", "mod", []string{"internal/tui/model.go", "go.mod", "modfile/x.go"}, "", 2},
		{"substring in filename", "odel", []string{"internal/tui/model.go", "cmd/main.go"}, "internal/tui/model.go", 1},
		{"shorter path breaks a tie", "main.go", []string{"a/b/c/main.go", "a/main.go"}, "a/main.go", 2},
		{"empty query", "", []string{"a.go", "b.go"}, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			results := scoreResults(c.query, c.paths)
			if c.count == 0 && len(results) != 0 {
				t.Fatalf("got %d results, want none", len(results))
			}
			if len(results) < c.count {
				t.Fatalf("got %d results, want at least %d", len(results), c.count)
			}
			if c.want != "" && results[0].Path != c.want {
				t.Errorf("best match: got %q, want %q", results[0].Path, c.want)
			}
		})
	}
}

func TestFileSearchPopup_Render_Empty(t *testing.T) {
	p := NewFileSearchPopup()
	lines := p.Render(80)
	if len(lines) != 0 {
		t.Errorf("empty popup should render 0 lines, got %d", len(lines))
	}
}

func TestFileSearchPopup_Render_WithResults(t *testing.T) {
	p := NewFileSearchPopup()
	p.results = []ScoredResult{
		{Path: "src/main.go", Score: 0},
		{Path: "src/util.go", Score: 20},
		{Path: "test/main_test.go", Score: 50},
	}
	p.visible = true
	lines := p.Render(80)
	if len(lines) == 0 {
		t.Fatal("expected non-empty render")
	}
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "src/main.go") {
		t.Errorf("first result missing: %q", joined)
	}
}

func TestFileSearchPopup_SelectionWrap(t *testing.T) {
	p := NewFileSearchPopup()
	p.results = []ScoredResult{
		{Path: "a.go", Score: 0},
		{Path: "b.go", Score: 20},
	}
	p.visible = true
	p.MoveDown()
	if p.selected != 1 {
		t.Errorf("after MoveDown: selected=%d, want 1", p.selected)
	}
	p.MoveDown()
	if p.selected != 0 {
		t.Errorf("after second MoveDown (wrap): selected=%d, want 0", p.selected)
	}
}

func TestFileSearchPopup_SelectedPath(t *testing.T) {
	p := NewFileSearchPopup()
	p.results = []ScoredResult{
		{Path: "a.go", Score: 0},
		{Path: "b.go", Score: 20},
	}
	p.visible = true
	p.selected = 1
	got := p.SelectedPath()
	if got != "b.go" {
		t.Errorf("SelectedPath: got %q, want %q", got, "b.go")
	}
}

func TestReplaceAtQuery_RetainsAtPrefix(t *testing.T) {
	m := New(nil, "")
	m.editor.SetValue("please read @mod")
	m.replaceAtQuery("src/model.go")
	got := m.editor.Value()
	want := "@src/model.go "
	if !strings.HasSuffix(got, want) {
		t.Errorf("replaceAtQuery: got %q, want suffix %q", got, want)
	}
	wantFull := "please read @src/model.go "
	if got != wantFull {
		t.Errorf("replaceAtQuery: got %q, want %q", got, wantFull)
	}
}

func TestReplaceAtQuery_TrailingSpacePreventsRetrigger(t *testing.T) {
	m := New(nil, "")
	m.editor.SetValue("@mod")
	m.replaceAtQuery("model.go")
	// After replacement, extractAtQuery should return false because of trailing space.
	_, ok := m.extractAtQuery()
	if ok {
		t.Error("extractAtQuery should return false after replaceAtQuery (trailing space)")
	}
}

func TestConfirmFileSearch_Tab(t *testing.T) {
	m := New(nil, "")
	m.editor.SetValue("@main")
	m.fileSearching = true
	m.fileSearch.query = "main"
	m.fileSearch.results = []ScoredResult{
		{Path: "cmd/main.go", Score: 0},
		{Path: "main_test.go", Score: 20},
	}
	m.fileSearch.visible = true
	m.fileSearch.selected = 0

	ok := m.confirmFileSearch()
	if !ok {
		t.Fatal("confirmFileSearch should return true")
	}
	got := m.editor.Value()
	want := "@cmd/main.go "
	if got != want {
		t.Errorf("after confirmFileSearch: got %q, want %q", got, want)
	}
	if m.fileSearching {
		t.Error("fileSearching should be false after confirm")
	}
	if m.fileSearch.visible {
		t.Error("popup should be hidden after confirm")
	}
}

func manyResults(n int) []ScoredResult {
	var rs []ScoredResult
	for i := 0; i < n; i++ {
		rs = append(rs, ScoredResult{Path: fmt.Sprintf("file%02d.go", i), Score: i})
	}
	return rs
}

func TestFileSearchPopup_SelectedRowStaysVisible(t *testing.T) {
	p := NewFileSearchPopup()
	p.results = manyResults(15)
	p.visible = true
	for i := 0; i < 12; i++ {
		p.MoveDown()
	}
	joined := StripAnsi(strings.Join(p.Render(80), "\n"))
	if !strings.Contains(joined, "› file12.go") {
		t.Fatalf("selected row not visible:\n%s", joined)
	}
	if strings.Contains(joined, "file00.go") {
		t.Errorf("window should have scrolled past file00.go:\n%s", joined)
	}
	if !strings.Contains(joined, "... 5 more") {
		t.Errorf("missing more line:\n%s", joined)
	}

	// Wrapping up from the top goes to the last row, which must be visible.
	p.selected = 0
	p.offset = 0
	p.MoveUp()
	joined = StripAnsi(strings.Join(p.Render(80), "\n"))
	if !strings.Contains(joined, "› file14.go") {
		t.Fatalf("last row not visible after wrap:\n%s", joined)
	}

	// Wrapping down from the bottom returns to the top.
	p.MoveDown()
	joined = StripAnsi(strings.Join(p.Render(80), "\n"))
	if !strings.Contains(joined, "› file00.go") {
		t.Fatalf("first row not visible after wrap:\n%s", joined)
	}
}

func TestFileSearchPopup_SetResultsResetsOffset(t *testing.T) {
	p := NewFileSearchPopup()
	p.results = manyResults(15)
	p.visible = true
	p.selected = 14
	p.offset = 5
	p.SetResults("", manyResults(15))
	if p.offset != 0 || p.selected != 0 {
		t.Errorf("offset=%d selected=%d, want 0 0", p.offset, p.selected)
	}
}

func TestRankFileResults_ScoresBeforeCap(t *testing.T) {
	var lines []string
	for i := 0; i < maxFileResults+20; i++ {
		lines = append(lines, fmt.Sprintf("deep/dir/x%02d/notes_target.txt", i))
	}
	// The exact match comes last in the raw output; it must still win.
	lines = append(lines, "target")
	got := rankFileResults("target", lines)
	if len(got) != maxFileResults {
		t.Fatalf("len=%d, want %d", len(got), maxFileResults)
	}
	if got[0].Path != "target" {
		t.Errorf("best match = %q, want %q", got[0].Path, "target")
	}
}

func TestFdArgs(t *testing.T) {
	args := fdArgs("-x")
	if len(args) < 2 || args[len(args)-2] != "--" || args[len(args)-1] != "-x" {
		t.Errorf("fd args must end with -- query: %v", args)
	}
	if !slices.Contains(args, "-F") {
		t.Errorf("fd args must match the query as plain text (-F): %v", args)
	}
}

// walkFiles matches names without regard to case, treats regex characters as
// plain text, and skips .git folders.
func TestWalkFiles(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{
		"Main.go",
		"sub/main_test.go",
		"sub/other.txt",
		"a.b/main(1).go",
		".git/main.go",
	} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := walkFiles(context.Background(), root, "main")
	for i, p := range got {
		rel, _ := filepath.Rel(root, p)
		got[i] = filepath.ToSlash(rel)
	}
	slices.Sort(got)
	want := []string{"Main.go", "a.b/main(1).go", "sub/main_test.go"}
	if !slices.Equal(got, want) {
		t.Errorf("walkFiles(main) = %v, want %v", got, want)
	}

	got = walkFiles(context.Background(), root, "(1)")
	if len(got) != 1 {
		t.Errorf("walkFiles((1)) = %v, want one match", got)
	}
}

// A cancelled context stops the walk.
func TestWalkFiles_Cancelled(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := walkFiles(ctx, root, "main"); len(got) != 0 {
		t.Errorf("walkFiles after cancel = %v, want none", got)
	}
}

// Typing starts a delayed search. The search runs only if the query has not
// changed since.
func TestFileSearchDebounce(t *testing.T) {
	m := New(nil, "")
	m.fileSearching = true
	m.fileSearch.query = "mai"

	_, cmd := m.Update(fileSearchDebounceMsg{query: "ma"})
	if cmd != nil {
		t.Error("an old query must not start a search")
	}
	_, cmd = m.Update(fileSearchDebounceMsg{query: "mai"})
	if cmd == nil {
		t.Error("the current query must start a search")
	}

	m.fileSearching = false
	_, cmd = m.Update(fileSearchDebounceMsg{query: "mai"})
	if cmd != nil {
		t.Error("no search may start after file search closed")
	}
}

// A file name can hold an escape sequence (for example in a cloned repo).
// The list shows it without the sequence; the selected value stays the real
// path.
func TestFileSearchPopup_Render_SanitizesPath(t *testing.T) {
	path := "src/evil\x1b]52;c;aGk=\x07\x1b[2J.go"
	p := NewFileSearchPopup()
	p.results = []ScoredResult{{Path: "a.go"}, {Path: path}}
	p.visible = true
	joined := strings.Join(p.Render(80), "\n")
	if strings.Contains(joined, "]52") || strings.Contains(joined, "[2J") || strings.ContainsRune(joined, '\x07') {
		t.Errorf("render has a raw escape sequence: %q", joined)
	}
	if !strings.Contains(joined, "src/evil.go") {
		t.Errorf("render missing cleaned path: %q", joined)
	}
	p.selected = 1
	if got := p.SelectedPath(); got != path {
		t.Errorf("SelectedPath = %q, want %q", got, path)
	}
}

// Results with the same score and path length come in path order, whatever
// order the paths arrive in.
func TestScoreResultsTieBreaksByPath(t *testing.T) {
	a := []string{"d/x.go", "b/x.go", "c/x.go", "a/x.go"}
	b := []string{"a/x.go", "c/x.go", "b/x.go", "d/x.go"}
	want := []string{"a/x.go", "b/x.go", "c/x.go", "d/x.go"}
	for _, paths := range [][]string{a, b} {
		var got []string
		for _, r := range scoreResults("x", paths) {
			got = append(got, r.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("order = %q, want %q", got, want)
		}
	}
}
