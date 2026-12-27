package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/rivo/uniseg"
)

const (
	maxPreviewRows     = 8
	maxPreviewRowBytes = 16000
)

const (
	noMatchText  = "No diff: the old text is not in the file"
	emptyOldText = "No diff: old_string is empty, so the edit will fail"
)

type callPreview struct {
	note     string
	rows     []previewRow
	short    string
	empty    string
	controls bool
	cut      bool
	keys     []string

	wrapped  []previewRow
	wrappedW int
}

type previewRow struct {
	kind byte
	text string
}

func newCallPreview(tool string, input json.RawMessage, file targetFile) *callPreview {
	hasControls := func(s string) bool {
		_, found := promptText(strings.ReplaceAll(s, "\r\n", "\n"))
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
		p := &callPreview{short: "v shows the diff", controls: hasControls(in.OldString) || hasControls(in.NewString)}
		if in.OldString == "" {
			p.empty = emptyOldText
			return p
		}
		diff, _ := promptText(file.diff)
		matches := file.matches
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
		p.keys = []string{"old_string", "new_string"}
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
		p := &callPreview{short: "v shows the file", controls: hasControls(in.Content), keys: []string{"content"}}
		what := tlTheme.Notice.Render("cannot check the file")
		switch file.state {
		case fileMissing:
			what = tlTheme.Hint.Render("new file")
		case fileExists:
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

func (p *callPreview) addWritten(content string) {
	if content == "" {
		return
	}
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	numWidth := len(fmt.Sprint(len(lines)))
	for i, l := range lines {
		l, _ = promptText(trimCR(l))
		p.addRow('+', fmt.Sprintf("%*d  + %s", numWidth, i+1, l))
	}
}

func (p *callPreview) addRow(kind byte, line string) {
	if len(line) > maxPreviewRowBytes {
		line = strings.ToValidUTF8(line[:maxPreviewRowBytes], "") + "…"
		p.cut = true
	}
	p.rows = append(p.rows, previewRow{kind, expandTabs(line)})
}

func (p *callPreview) noteCut() {
	if p.cut {
		p.note += tlTheme.Hint.Render(" · ") + tlTheme.Notice.Render("a very long line is not shown in full")
	}
}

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

func drawRows(rows []previewRow, width int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = panelIndent + tintDiffLine(r.kind, ellipsize(r.text, width), width)
	}
	return out
}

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

func (p *callPreview) covers(key string) bool { return p != nil && slices.Contains(p.keys, key) }

func (p *callPreview) hasContent() bool { return p != nil && (len(p.rows) > 0 || p.empty != "") }
