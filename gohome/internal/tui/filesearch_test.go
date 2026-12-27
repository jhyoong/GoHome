package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScoreResults(t *testing.T) {
	for _, c := range []struct {
		name  string
		query string
		paths []string
		want  string
		count int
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
	m.fileSearch.query = "mod"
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
	m.fileSearch.query = "mod"
	m.replaceAtQuery("model.go")
	if _, ok := atQuery(m.editor.Value()); ok {
		t.Error("atQuery should return false after replaceAtQuery (trailing space)")
	}
}

func TestConfirmFileSearch_Tab(t *testing.T) {
	m := New(nil, "")
	m.editor.SetValue("@main")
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
	if m.fileSearch.query != "" {
		t.Error("the query should be empty after confirm")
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
	if !strings.Contains(joined, "... 2 more") {
		t.Errorf("missing more line:\n%s", joined)
	}

	p.selected = 0
	p.offset = 0
	p.MoveUp()
	joined = StripAnsi(strings.Join(p.Render(80), "\n"))
	if !strings.Contains(joined, "› file14.go") {
		t.Fatalf("last row not visible after wrap:\n%s", joined)
	}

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
	lines = append(lines, "target")
	got := rankFileResults("target", lines)
	if len(got) != maxFileResults {
		t.Fatalf("len=%d, want %d", len(got), maxFileResults)
	}
	if got[0].Path != "target" {
		t.Errorf("best match = %q, want %q", got[0].Path, "target")
	}
}

func fakeFd(t *testing.T, script string) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake fd is a shell script")
	}
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "fd"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

func runSearch(t *testing.T, query string) []string {
	t.Helper()
	msg := searchFilesCmd(context.Background(), query)().(FileSearchResultMsg)
	if msg.Query != query {
		t.Errorf("result for %q, want %q", msg.Query, query)
	}
	paths := []string{}
	for _, r := range msg.Results {
		paths = append(paths, r.Path)
	}
	return paths
}

func TestFdSearchMatchesTheRelativePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "parent")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	args := fakeFd(t, `cat <<'LIST'
main.go
./internal/tui/chat.go
internal/tui/chat_layout.go
internal/agent/Tui.go
docs/my notes.md
LIST`)
	searchWithFd(context.Background(), "") // macOS starts new scripts slowly
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"internal/tui", []string{"internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"TUI/Chat", []string{"internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"tui", []string{"internal/agent/Tui.go", "internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"notes", []string{"docs/my notes.md"}},
		{"parent", []string{}},
		{"-x", []string{}},
	} {
		if got := runSearch(t, tt.query); !slices.Equal(got, tt.want) {
			t.Errorf("search %q = %q, want %q", tt.query, got, tt.want)
		}
		got, err := os.ReadFile(args)
		if err != nil {
			t.Fatal(err)
		}
		if want := "--type\nf\n--color\nnever\n"; string(got) != want {
			t.Errorf("fd args for %q = %q, want %q", tt.query, got, want)
		}
	}
}

func TestFdSearchKeepsResultsAtTheTimeLimit(t *testing.T) {
	listed := filepath.Join(t.TempDir(), "listed")
	fakeFd(t, "printf 'a/main.go\\nb/main.go\\nc/main.g'; : > '"+listed+"'; sleep 20")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(listed); err == nil {
				time.Sleep(200 * time.Millisecond)
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	start := time.Now()
	got := searchWithFd(ctx, "main")
	if want := []string{"a/main.go", "b/main.go"}; !slices.Equal(got, want) {
		t.Errorf("results = %q, want %q", got, want)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("search took %v after the limit", d)
	}
}

func TestFdSearchKeepsResultsAfterAnError(t *testing.T) {
	fakeFd(t, "echo main.go; exit 1")
	if got, want := searchWithFd(context.Background(), "main"), []string{"main.go"}; !slices.Equal(got, want) {
		t.Errorf("results = %q, want %q", got, want)
	}
}

func TestWalkSearchMatchesTheRelativePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "parent")
	for _, f := range []string{"main.go", "internal/tui/chat.go", "internal/tui/chat_layout.go", "internal/agent/Tui.go", ".git/internal/tui/x"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	t.Setenv("PATH", t.TempDir())
	native := filepath.Join("internal", "tui")
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"internal/tui", []string{"internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{native, []string{"internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"TUI/Chat", []string{"internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"tui", []string{"internal/agent/Tui.go", "internal/tui/chat.go", "internal/tui/chat_layout.go"}},
		{"parent", []string{}},
	} {
		got := runSearch(t, tt.query)
		for i := range got {
			got[i] = filepath.ToSlash(got[i])
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("search %q = %q, want %q", tt.query, got, tt.want)
		}
	}
	if got := walkFiles(context.Background(), root, "parent"); len(got) != 0 {
		t.Errorf("a parent folder matched: %q", got)
	}
}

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

func TestFileSearchDebounce(t *testing.T) {
	m := New(nil, "")
	m.fileSearch.query = "mai"

	_, cmd := m.Update(fileSearchDebounceMsg{query: "ma"})
	if cmd != nil {
		t.Error("an old query must not start a search")
	}
	_, cmd = m.Update(fileSearchDebounceMsg{query: "mai"})
	if cmd == nil {
		t.Error("the current query must start a search")
	}

	m.fileSearch.Hide()
	_, cmd = m.Update(fileSearchDebounceMsg{query: "mai"})
	if cmd != nil {
		t.Error("no search may start after file search closed")
	}
}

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
