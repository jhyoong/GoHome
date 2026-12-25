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

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	maxFileResults  = 50
	maxVisibleFiles = 10
)

var fileSearchBorder = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

type ScoredResult struct {
	Path  string
	Score int
}

type FileSearchResultMsg struct {
	Query   string
	Results []ScoredResult
}

type FileSearchPopup struct {
	query    string
	results  []ScoredResult
	selected int
	offset   int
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
		return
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

	end := min(p.offset+maxVisibleFiles, len(p.results))
	visible := p.results[p.offset:end]

	border := fileSearchBorder.Render(strings.Repeat("─", width))
	lines := []string{border}
	for j, r := range visible {
		i := p.offset + j
		prefix := "  "
		if i == p.selected {
			prefix = selMarker + " "
		}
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
	return append(lines, border)
}

const fileSearchDelay = 150 * time.Millisecond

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
		return FileSearchResultMsg{Query: query, Results: rankFileResults(query, paths)}
	}
}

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

func fdArgs(query string) []string {
	return []string{"--type", "f", "--color", "never", "-F", "--", query}
}

func walkFiles(ctx context.Context, root, query string) []string {
	q := strings.ToLower(query)
	var paths []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil {
			return nil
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
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score < results[j].Score
		}
		if len(results[i].Path) != len(results[j].Path) {
			return len(results[i].Path) < len(results[j].Path)
		}
		return results[i].Path < results[j].Path
	})
	return results
}
