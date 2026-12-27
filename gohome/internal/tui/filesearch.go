package tui

import (
	"bufio"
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
	stop     context.CancelFunc
}

func NewFileSearchPopup() *FileSearchPopup {
	return &FileSearchPopup{stop: func() {}}
}

func (p *FileSearchPopup) open(query string) tea.Cmd {
	p.query = query
	p.selected = 0
	p.offset = 0
	return debounceFileSearch(query)
}

func (p *FileSearchPopup) search(query string) tea.Cmd {
	if query != p.query {
		return nil
	}
	p.stop()
	var ctx context.Context
	ctx, p.stop = context.WithCancel(context.Background())
	return searchFilesCmd(ctx, query)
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
	p.stop()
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
	if below := len(p.results) - end; below > 0 {
		lines = append(lines, fmt.Sprintf("  ... %d more", below))
	} else if p.offset > 0 {
		lines = append(lines, fmt.Sprintf("  ... %d above", p.offset))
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

func searchFilesCmd(ctx context.Context, query string) tea.Cmd {
	return func() tea.Msg {
		limited, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()

		var paths []string
		if _, err := exec.LookPath("fd"); err == nil {
			paths = searchWithFd(limited, query)
		} else {
			paths = walkFiles(limited, ".", query)
		}
		if ctx.Err() != nil {
			return nil
		}
		return FileSearchResultMsg{Query: query, Results: rankFileResults(query, paths)}
	}
}

func searchWithFd(ctx context.Context, query string) []string {
	cmd := exec.CommandContext(ctx, "fd", "--type", "f", "--color", "never")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	defer context.AfterFunc(ctx, func() { _ = out.Close() })()

	var paths []string
	for r := bufio.NewReader(out); ; {
		line, err := r.ReadString('\n')
		if err != nil {
			break
		}
		if path := filepath.Clean(strings.TrimSuffix(line, "\n")); pathContains(path, query) {
			paths = append(paths, path)
		}
	}
	_ = cmd.Wait()
	return paths
}

func foldPath(path string) string {
	return strings.ToLower(filepath.ToSlash(path))
}

func pathContains(path, query string) bool {
	return strings.Contains(foldPath(path), foldPath(query))
}

func walkFiles(ctx context.Context, root, query string) []string {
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
		rel, err := filepath.Rel(root, path)
		if err == nil && d.Type().IsRegular() && pathContains(rel, query) {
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
	q := foldPath(query)
	var results []ScoredResult
	for _, p := range paths {
		base := strings.ToLower(filepath.Base(p))
		var score int
		switch {
		case base == q:
			score = 0
		case strings.HasPrefix(base, q):
			score = 20
		case strings.Contains(base, q):
			score = 50
		case pathContains(p, query):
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
