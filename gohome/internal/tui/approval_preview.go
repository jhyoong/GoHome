package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rivo/uniseg"
)

const (
	// maxPreviewRows is how many lines of a change show before v expands it.
	maxPreviewRows = 8
	// maxPreviewRowBytes cuts a very long line, so that a frame does not
	// measure all of it. The note after the path says so.
	maxPreviewRowBytes = 16000
)

const noMatchText = "No diff: the old text is not in the file"

// callPreview is what an edit or write prompt shows of the change. It is built
// once, when the prompt is created. The user decides from it, so it must not
// hide a part of the change without saying so.
type callPreview struct {
	note     string // goes after the path; styled
	rows     []previewRow
	short    string // replaces the rows in a low window
	empty    string // shown when there are no rows, may be ""
	controls bool   // the new text holds control characters

	// wrapped holds the rows wrapped to wrappedW columns, for v.
	wrapped  []previewRow
	wrappedW int
}

// previewRow is a line of a change: its text, and '+', '-' or ' '.
type previewRow struct {
	kind byte
	text string
}

// newCallPreview returns the preview of an edit or write call, and nil for
// another tool or input it cannot read. A relative path is in folder dir, or in
// the folder of the process when dir is "".
func newCallPreview(tool string, input json.RawMessage, dir string) *callPreview {
	resolve := func(path string) string {
		if dir == "" || path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(dir, path)
	}
	hasControls := func(s string) bool {
		_, found := showControls(strings.ReplaceAll(s, "\r\n", "\n"))
		return found
	}
	switch tool {
	case "edit":
		var in struct {
			editDiffInput
			ReplaceAll bool `json:"replace_all"`
		}
		if json.Unmarshal(input, &in) != nil || in.Path == "" {
			return nil
		}
		in.Path = resolve(in.Path)
		p := &callPreview{short: "v shows the diff", controls: hasControls(in.NewString)}
		diff := editDiff(in.editDiffInput)
		if diff == "" {
			p.empty = noMatchText
			return p
		}
		add, del := diffCounts(diff)
		p.note = tlTheme.OKMarker.Render(fmt.Sprintf("+%d", add)) + " " + tlTheme.ErrMarker.Render(fmt.Sprintf("-%d", del))
		if in.ReplaceAll {
			p.note += tlTheme.Hint.Render(" · ") + tlTheme.Notice.Render("every match")
		}
		p.setRows(diff)
		return p
	case "write":
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if json.Unmarshal(input, &in) != nil || in.Path == "" {
			return nil
		}
		p := &callPreview{short: "v shows the file", controls: hasControls(in.Content)}
		what := tlTheme.Hint.Render("new file")
		if _, err := os.Stat(resolve(in.Path)); err == nil {
			what = tlTheme.Notice.Render("replaces the file")
		}
		text := buildWritePreview(in.Content)
		n := 0
		if text != "" {
			n = strings.Count(text, "\n") + 1
		}
		unit := "lines"
		if n == 1 {
			unit = "line"
		}
		p.note = what + tlTheme.Hint.Render(fmt.Sprintf(" · %d %s", n, unit))
		if text != "" {
			p.setRows(text)
		}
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
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	numWidth := len(fmt.Sprint(len(lines)))
	var sb strings.Builder
	sb.Grow(len(content) + len(lines)*(numWidth+5))
	for i, l := range lines {
		fmt.Fprintf(&sb, "%*d  + %s\n", numWidth, i+1, shownLine(l))
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// setRows splits a preview into rows. A very long line is cut, with a mark in
// the row and in the note.
func (p *callPreview) setRows(text string) {
	cut := false
	for _, l := range strings.Split(text, "\n") {
		kind := diffLineMarker(l)
		if len(l) > maxPreviewRowBytes {
			l = strings.ToValidUTF8(l[:maxPreviewRowBytes], "") + "…"
			cut = true
		}
		p.rows = append(p.rows, previewRow{kind, expandTabs(l)})
	}
	if cut {
		p.note += tlTheme.Hint.Render(" · ") + tlTheme.Notice.Render("a very long line is not shown in full")
	}
}

// wrapTo returns the rows wrapped to width columns.
func (p *callPreview) wrapTo(width int) []previewRow {
	if p.wrappedW != width {
		p.wrapped, p.wrappedW = nil, width
		for _, r := range p.rows {
			for _, l := range wrapRow(r.text, width) {
				p.wrapped = append(p.wrapped, previewRow{r.kind, l})
			}
		}
	}
	return p.wrapped
}

// wrapRow breaks a line of a preview at any character, so that every space
// stays. Lines after the first start below the text, without a number.
func wrapRow(l string, width int) []string {
	if len(l) <= width || VisualWidth(l) <= width {
		return []string{l}
	}
	rest := strings.TrimLeft(l, " ")
	rest = strings.TrimLeft(rest, "0123456789")
	indent := strings.Repeat(" ", len(l)-len(rest)+len("  + "))
	if len(indent) > width/2 {
		indent = ""
	}
	var out []string
	var line strings.Builder
	col, state := 0, -1
	for l != "" {
		var cluster string
		var w int
		cluster, l, w, state = uniseg.FirstGraphemeClusterInString(l, state)
		if col > len(indent) && col+w > width {
			out = append(out, line.String())
			line.Reset()
			line.WriteString(indent)
			col = len(indent)
		}
		line.WriteString(cluster)
		col += w
	}
	return append(out, line.String())
}

// drawRows renders rows, width columns wide, with the tint of the chat's diff.
func drawRows(rows []previewRow, width int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		text := ellipsize(r.text, width)
		switch r.kind {
		case '-':
			text = fillBackground(tlTheme.DiffDel.Render(text), width, tlTheme.DiffDel)
		case '+':
			text = fillBackground(tlTheme.DiffAdd.Render(text), width, tlTheme.DiffAdd)
		default:
			rest := strings.TrimLeft(strings.TrimLeft(text, " "), "0123456789")
			n := len(text) - len(rest)
			text = tlTheme.DiffLineNo.Render(text[:n]) + rest
		}
		out[i] = panelIndent + text
	}
	return out
}

// section draws the preview. Collapsed, it has at most maxPreviewRows lines,
// cut to the window. Expanded, it has all of them, wrapped.
func (p *callPreview) section(expanded bool, scroll *scrollState, width int) panelSection {
	if len(p.rows) == 0 {
		return panelSection{lines: []string{panelIndent + tlTheme.Notice.Render(p.empty)}}
	}
	textW := panelTextWidth(width)
	if expanded {
		rows := p.wrapTo(textW)
		return panelSection{count: len(rows), draw: func(from, to int) []string { return drawRows(rows[from:to], textW) },
			scroll: scroll, hint: "v show less"}
	}
	rows := p.rows[:min(len(p.rows), maxPreviewRows)]
	s := panelSection{lines: drawRows(rows, textW), short: []string{tlTheme.Hint.Render(panelIndent + p.short)}}
	var more []string
	if n := len(p.rows) - len(rows); n > 0 {
		more = append(more, fmt.Sprintf("+%d more lines", n))
	}
	for _, r := range rows {
		if VisualWidth(r.text) > textW {
			more = append(more, "long lines are cut")
			break
		}
	}
	if len(more) > 0 {
		s.lines = append(s.lines, tlTheme.Hint.Render(panelIndent+strings.Join(append(more, "v shows all"), " · ")))
	}
	return s
}

// hasContent reports whether the preview has anything to show below the path.
func (p *callPreview) hasContent() bool { return p != nil && (len(p.rows) > 0 || p.empty != "") }
