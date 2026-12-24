package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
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
	cut      bool   // a very long line is not shown in full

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
		in.Path = tools.ResolveIn(dir, in.Path)
		p := &callPreview{short: "v shows the diff", controls: hasControls(in.NewString)}
		diff, matches := editDiff(in.editDiffInput)
		if diff == "" {
			p.empty = noMatchText
			return p
		}
		switch {
		case matches == 0:
			p.note = tlTheme.Notice.Render("cannot read the file")
		case matches > 1 && !in.ReplaceAll:
			p.note = tlTheme.Notice.Render(fmt.Sprintf("%d matches: the edit will fail", matches))
		case in.ReplaceAll:
			p.note = diffCountText(diff) + tlTheme.Hint.Render(" · ") + tlTheme.Notice.Render("every match")
		default:
			p.note = diffCountText(diff)
		}
		for _, l := range strings.Split(diff, "\n") {
			p.addRow(diffLineMarker(l), l)
		}
		p.noteCut()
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
		if _, err := os.Stat(tools.ResolveIn(dir, in.Path)); err == nil {
			what = tlTheme.Notice.Render("replaces the file")
		}
		p.addWritten(in.Content)
		unit := "lines"
		if len(p.rows) == 1 {
			unit = "line"
		}
		p.note = what + tlTheme.Hint.Render(fmt.Sprintf(" · %d %s", len(p.rows), unit))
		p.noteCut()
		return p
	}
	return nil
}

// addWritten adds content as added lines, in the format of generateEditDiff.
func (p *callPreview) addWritten(content string) {
	if content == "" {
		return
	}
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	numWidth := len(fmt.Sprint(len(lines)))
	for i, l := range lines {
		p.addRow('+', fmt.Sprintf("%*d  + %s", numWidth, i+1, shownLine(l)))
	}
}

// addRow adds a line of the change. A very long one is cut, with a mark.
func (p *callPreview) addRow(kind byte, line string) {
	if len(line) > maxPreviewRowBytes {
		line = strings.ToValidUTF8(line[:maxPreviewRowBytes], "") + "…"
		p.cut = true
	}
	p.rows = append(p.rows, previewRow{kind, expandTabs(line)})
}

// noteCut says in the note that addRow has cut a line.
func (p *callPreview) noteCut() {
	if p.cut {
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
		out[i] = panelIndent + tintDiffLine(r.kind, ellipsize(r.text, width), width)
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
		if _, rest := takeWidth(r.text, textW); rest != "" {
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
