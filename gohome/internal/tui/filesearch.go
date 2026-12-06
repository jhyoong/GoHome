package tui

import (
	"context"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	maxFileResults  = 50
	maxVisibleFiles = 10
)

var fileSearchBorder = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

// ScoredResult is a file path with a relevance score.
// Exported so that tests in tui_test (external package) can construct them.
type ScoredResult struct {
	Path  string
	Score int
}

// FileSearchResultMsg is sent when file search results arrive.
// Exported so tui_test (external package) can construct it for Task 7 tests.
type FileSearchResultMsg struct {
	Query   string
	Results []ScoredResult
}

// FileSearchPopup renders a floating list of file search results.
type FileSearchPopup struct {
	query    string
	results  []ScoredResult
	selected int
	offset   int // index of the first visible row
	visible  bool
}

func NewFileSearchPopup() *FileSearchPopup {
	return &FileSearchPopup{}
}

func (p *FileSearchPopup) MoveDown() {
	if len(p.results) == 0 {
		return
	}
	p.selected = (p.selected + 1) % len(p.results)
	p.clampOffset()
}

func (p *FileSearchPopup) MoveUp() {
	if len(p.results) == 0 {
		return
	}
	p.selected--
	if p.selected < 0 {
		p.selected = len(p.results) - 1
	}
	p.clampOffset()
}

// clampOffset scrolls the window so the selected row is visible.
func (p *FileSearchPopup) clampOffset() {
	if p.selected < p.offset {
		p.offset = p.selected
	}
	if p.selected >= p.offset+maxVisibleFiles {
		p.offset = p.selected - maxVisibleFiles + 1
	}
}

func (p *FileSearchPopup) SelectedPath() string {
	if len(p.results) == 0 || p.selected >= len(p.results) {
		return ""
	}
	return p.results[p.selected].Path
}

func (p *FileSearchPopup) SetResults(query string, results []ScoredResult) {
	if query != p.query {
		return // stale
	}
	p.results = results
	p.selected = 0
	p.offset = 0
	p.visible = len(results) > 0
}

func (p *FileSearchPopup) Hide() {
	p.visible = false
	p.results = nil
	p.selected = 0
	p.offset = 0
	p.query = ""
}

func (p *FileSearchPopup) Render(width int) []string {
	if !p.visible || len(p.results) == 0 {
		return nil
	}

	end := p.offset + maxVisibleFiles
	if end > len(p.results) {
		end = len(p.results)
	}
	visible := p.results[p.offset:end]

	topBorder := fileSearchBorder.Render(strings.Repeat("─", width))
	var lines []string
	lines = append(lines, topBorder)
	for j, r := range visible {
		i := p.offset + j
		prefix := "  "
		if i == p.selected {
			prefix = selMarker + " "
		}
		// File names are untrusted (a cloned repo can hold any name), so
		// control sequences are removed for display only.
		line := prefix + sanitizeText(r.Path)
		if VisualWidth(line) > width {
			line = TruncateText(line, width)
		}
		if i == p.selected {
			line = selectRow(line, width)
		}
		lines = append(lines, line)
	}
	if len(p.results) > maxVisibleFiles {
		lines = append(lines, fmt.Sprintf("  ... %d more", len(p.results)-maxVisibleFiles))
	}
	botBorder := fileSearchBorder.Render(strings.Repeat("─", width))
	lines = append(lines, botBorder)
	return lines
}

// fileSearchDelay is how long typing must pause before a search starts, so
// a fast typist does not start one search per key.
const fileSearchDelay = 150 * time.Millisecond

// fileSearchDebounceMsg fires fileSearchDelay after the query changed. The
// search runs only if the query is still the same.
type fileSearchDebounceMsg struct{ query string }

func debounceFileSearch(query string) tea.Cmd {
	return tea.Tick(fileSearchDelay, func(time.Time) tea.Msg {
		return fileSearchDebounceMsg{query: query}
	})
}

func searchFilesCmd(query string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		var paths []string
		if _, err := exec.LookPath("fd"); err == nil {
			paths = searchWithFd(ctx, query)
		} else {
			paths = walkFiles(ctx, ".", query)
		}
		if len(paths) == 0 {
			return FileSearchResultMsg{Query: query, Results: nil}
		}
		return FileSearchResultMsg{Query: query, Results: rankFileResults(query, paths)}
	}
}

// searchWithFd lists files whose name contains query, using fd. fd skips
// files ignored by git.
func searchWithFd(ctx context.Context, query string) []string {
	out, err := exec.CommandContext(ctx, "fd", fdArgs(query)...).Output()
	if err != nil {
		return nil
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// fdArgs returns the fd arguments for a search. -F matches the query as plain
// text, not a regex. "--" stops fd from reading a query that starts with "-"
// as a flag.
func fdArgs(query string) []string {
	return []string{"--type", "f", "--color", "never", "-F", "--", query}
}

// walkFiles lists the regular files under root whose name contains query,
// ignoring case. It is used when fd is not installed, and works on every
// platform. .git folders are skipped. The walk stops when ctx ends, and
// returns what it found so far.
func walkFiles(ctx context.Context, root, query string) []string {
	q := strings.ToLower(query)
	var paths []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil {
			return nil // skip folders that cannot be read
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.Contains(strings.ToLower(d.Name()), q) {
			paths = append(paths, path)
		}
		return nil
	})
	return paths
}

// rankFileResults scores all paths, then keeps the best maxFileResults.
func rankFileResults(query string, paths []string) []ScoredResult {
	results := scoreResults(query, paths)
	if len(results) > maxFileResults {
		results = results[:maxFileResults]
	}
	return results
}

func scoreResults(query string, paths []string) []ScoredResult {
	if query == "" {
		return nil
	}
	q := strings.ToLower(query)
	var results []ScoredResult
	for _, p := range paths {
		base := strings.ToLower(filepath.Base(p))
		lp := strings.ToLower(p)
		var score int
		switch {
		case base == q:
			score = 0
		case strings.HasPrefix(base, q):
			score = 20
		case strings.Contains(base, q):
			score = 50
		case strings.Contains(lp, q):
			score = 70
		default:
			continue
		}
		results = append(results, ScoredResult{Path: p, Score: score})
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score < results[j].Score
		}
		return len(results[i].Path) < len(results[j].Path)
	})
	return results
}
