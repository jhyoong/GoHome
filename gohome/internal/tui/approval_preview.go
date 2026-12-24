package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	// maxPreviewRows is how many lines of a change show before v expands it.
	maxPreviewRows = 8
	// maxPreviewRowBytes cuts a very long line, so that a frame does not
	// measure all of it.
	maxPreviewRowBytes = 4000
)

const noMatchText = "No diff: the old text is not in the file"

// callPreview is what an edit or write prompt shows of the change. It is built
// once, when the prompt is created.
type callPreview struct {
	note  string   // goes after the path; styled
	lines []string // safe to show, in the format of generateEditDiff
	short string   // replaces the lines in a low window
	empty string   // shown when there are no lines, may be ""
}

// newCallPreview returns the preview of an edit or write call, and nil for
// another tool or input it cannot read.
func newCallPreview(tool string, input json.RawMessage) *callPreview {
	switch tool {
	case "edit":
		var in struct {
			Path       string `json:"path"`
			ReplaceAll bool   `json:"replace_all"`
		}
		if json.Unmarshal(input, &in) != nil || in.Path == "" {
			return nil
		}
		p := &callPreview{short: "v shows the diff"}
		diff := buildDiffPreview(string(input))
		if diff == "" {
			p.empty = noMatchText
			return p
		}
		p.lines = previewRows(diff)
		add, del := diffCounts(diff)
		p.note = tlTheme.OKMarker.Render(fmt.Sprintf("+%d", add)) + " " + tlTheme.ErrMarker.Render(fmt.Sprintf("-%d", del))
		if in.ReplaceAll {
			p.note += tlTheme.Hint.Render(" · ") + tlTheme.Notice.Render("every match")
		}
		return p
	case "write":
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if json.Unmarshal(input, &in) != nil || in.Path == "" {
			return nil
		}
		p := &callPreview{short: "v shows the file"}
		if text := buildWritePreview(in.Content); text != "" {
			p.lines = previewRows(text)
		}
		what := tlTheme.Hint.Render("new file")
		if _, err := os.Stat(in.Path); err == nil {
			what = tlTheme.Notice.Render("replaces the file")
		}
		unit := "lines"
		if len(p.lines) == 1 {
			unit = "line"
		}
		p.note = what + tlTheme.Hint.Render(fmt.Sprintf(" · %d %s", len(p.lines), unit))
		return p
	}
	return nil
}

// buildWritePreview shows content as added lines, in the format of
// generateEditDiff.
func buildWritePreview(content string) string {
	if content == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(sanitizeText(content), "\n"), "\n")
	numWidth := len(fmt.Sprint(len(lines)))
	var sb strings.Builder
	sb.Grow(len(content) + len(lines)*(numWidth+5))
	for i, l := range lines {
		fmt.Fprintf(&sb, "%*d  + %s\n", numWidth, i+1, l)
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// previewRows splits a preview into lines and cuts the very long ones.
func previewRows(text string) []string {
	rows := strings.Split(text, "\n")
	for i, r := range rows {
		if len(r) > maxPreviewRowBytes {
			rows[i] = strings.ToValidUTF8(r[:maxPreviewRowBytes], "")
		}
	}
	return rows
}

// section draws the preview. Collapsed, it has at most maxPreviewRows lines.
func (p *callPreview) section(expanded bool, scroll *scrollState, width int) panelSection {
	if len(p.lines) == 0 {
		return panelSection{lines: []string{panelIndent + tlTheme.Notice.Render(p.empty)}}
	}
	s := panelSection{lines: p.lines, style: func(lines []string) []string {
		out := renderDiffLines(strings.Join(lines, "\n"), panelTextWidth(width))
		for i, l := range out {
			out[i] = panelIndent + l
		}
		return out
	}}
	if expanded {
		s.scroll, s.hint = scroll, "v show less"
		return s
	}
	s.short = []string{tlTheme.Hint.Render(panelIndent + p.short)}
	if more := len(p.lines) - maxPreviewRows; more > 0 {
		s.lines = p.lines[:maxPreviewRows]
		s.tail = []string{tlTheme.Hint.Render(fmt.Sprintf("%s+%d more lines · v shows all", panelIndent, more))}
	}
	return s
}

// hasContent reports whether the preview has anything to show below the path.
func (p *callPreview) hasContent() bool { return p != nil && (len(p.lines) > 0 || p.empty != "") }
