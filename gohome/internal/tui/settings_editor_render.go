package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

var (
	editorGrey    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	editorKey     = lipgloss.NewStyle().Bold(true)
	editorAction  = lipgloss.NewStyle().Faint(true)
	editorTabOn   = lipgloss.NewStyle().Reverse(true)
	editorBanner  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	editorErrText = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

// Column widths of a row: label, value (narrower in a small terminal) and
// source ("(default)").
const (
	editorLabelW = 30
	editorValueW = 30
	editorSrcW   = 12
)

// valueWidth returns the value column width that lets a row fit width: the
// marker, label, value, source, "●" and "⟳" columns.
func valueWidth(width int) int {
	return min(editorValueW, max(width-(editorLabelW+editorSrcW+9), 8))
}

// editorLegend is footer line 2, always shown.
var editorLegend = []string{"⟳ applies after restart", "grey = not set in this file", "● unsaved"}

// Render returns the lines of the editor, at most maxH when that is set.
func (e *SettingsEditor) Render(width int) []string {
	head := e.renderHeader(width)
	foot := append([]string{strings.Repeat("─", width)}, e.promptLines(width)...)
	foot = append(foot, e.renderFooter(width)...)

	var body []string
	cursorLine := -1
	if e.screen == screenSave {
		body, cursorLine = e.renderSave(width)
	} else if e.objs[e.tab] == nil {
		body = []string{
			editorErrText.Render(truncLine("  This file could not be read: "+e.errs[e.tab].Error(), width)),
			truncLine("  Press Ctrl+E to fix it in $EDITOR.", width),
		}
	} else {
		rows := e.rows()
		merged := e.merged()
		view := e.view()
		for i, r := range rows {
			body = append(body, e.renderRow(r, i == e.cursor, view, merged, width))
			if i == e.cursor && e.edit != nil && e.edit.err != "" {
				line := pad("", 4+editorLabelW) + "✗ " + e.edit.err
				body = append(body, editorErrText.Render(truncLine(line, width)))
			}
		}
		cursorLine = e.cursor
	}

	if e.maxH <= 0 {
		e.viewH = len(body)
		return append(append(head, body...), foot...)
	}
	e.viewH = max(e.maxH-len(head)-len(foot), 0)
	e.scrollTo(cursorLine, len(body))
	if e.edit != nil && e.edit.err != "" && cursorLine+1 >= e.scroll+e.viewH && e.viewH > 1 {
		e.scroll++ // show the error line under the row too
	}
	end := min(e.scroll+e.viewH, len(body))
	out := append(append(head, body[e.scroll:end]...), foot...)
	if len(out) > e.maxH {
		// No room even for the header and footer: keep the title line and
		// as much of the footer as fits.
		out = append(out[:1], out[len(out)-e.maxH+1:]...)
	}
	return out
}

// scrollTo moves the window so that line, the selected row, is shown, with
// its heading when it is the first row under one.
func (e *SettingsEditor) scrollTo(line, n int) {
	if line >= 0 {
		top := line
		if line > 0 && e.rows()[line-1].kind == rowHeading {
			top = line - 1
		}
		if line == e.firstRow() {
			top = 0
		}
		if top < e.scroll {
			e.scroll = top
		}
		if line >= e.scroll+e.viewH {
			e.scroll = line - e.viewH + 1
		}
	}
	e.scroll = min(max(e.scroll, 0), max(n-e.viewH, 0))
}

// renderHeader returns the title line with the tabs and path, a separator,
// and the skipped-file banner on the Project tab.
func (e *SettingsEditor) renderHeader(width int) []string {
	tabs := ""
	for i, name := range []string{"Global", "Project"} {
		if e.dirty(i) {
			name += " ●"
		}
		if i == e.tab {
			tabs += editorTabOn.Render("[ "+name+" ]") + " "
		} else {
			tabs += "  " + name + "   "
		}
	}
	left := "Configuration   " + tabs
	if e.screen == screenSave {
		left = "Configuration › Save changes"
	}
	if e.screen == screenModel {
		left = "Configuration › " + []string{"Global", "Project"}[e.tab] + " › Models › " + e.model + "  "
	}
	if path := e.paths[e.tab]; path != "" && e.screen != screenSave {
		room := width - lipgloss.Width(left) - 2
		if room > 0 {
			path = ansi.Truncate(path, room, "…")
			left += strings.Repeat(" ", width-lipgloss.Width(left)-lipgloss.Width(path)) + path
		}
	}
	lines := []string{truncLine(left, width), strings.Repeat("─", width)}
	if e.tab == tabProject && e.skipped != nil {
		text := fmt.Sprintf("⟳ This file was skipped at startup (%s). Fixes apply after restart.", e.skipped)
		for l := range strings.SplitSeq(ansi.Wordwrap(text, max(width-1, 1), ""), "\n") {
			lines = append(lines, editorBanner.Render(truncLine(" "+l, width)))
		}
	}
	return lines
}

// renderRow returns one row of the main screen.
func (e *SettingsEditor) renderRow(r settingsRow, selected bool, view, merged config.Settings, width int) string {
	if r.kind == rowHeading {
		line := "  " + r.text
		if r.restart {
			line = pad(line, 3+editorLabelW+1+valueWidth(width)+1+editorSrcW+3) + "⟳"
		}
		return truncLine(line, width)
	}
	marker := " "
	if selected {
		marker = "▸"
	}
	if r.kind == rowAddModel || r.kind == rowWizard {
		return truncLine(" "+marker+" "+r.text, width)
	}

	var value, src string
	grey := false
	if r.kind == rowModel {
		value, src, grey = e.modelCells(r.text, view)
		if merged.DefaultModel == r.text {
			src = strings.TrimSpace(src + " ★ default")
		}
	} else {
		value, src, grey = e.fieldCells(r.field)
		if e.required(r.field) {
			value, src = "required", ""
		}
		if ok, why := e.applies(r.field, view); !ok {
			value = "—  " + why
		}
		if selected && e.edit != nil {
			value = e.inputCell(valueWidth(width))
		}
	}
	dot := " "
	if e.changed(e.tab, r.path()) {
		dot = "●"
	}
	restart := ""
	if r.restart {
		restart = "⟳"
	}
	label := r.text
	if r.kind == rowField {
		label = r.field.Label
	}
	labelW, valueW, srcW := editorLabelW, valueWidth(width), editorSrcW
	if r.kind == rowModel {
		// The source cell ("1 field overridden ★ default") is shown in full:
		// the label and value columns give up the room.
		labelW, srcW = 20, max(editorSrcW, lipgloss.Width(src))
		valueW = min(valueW, max(width-(3+labelW+1+1+srcW+3), 8))
	}
	line := " " + marker + " " + padCell(label, labelW) + " " + padCell(value, valueW) + " " +
		pad(src, srcW) + " " + dot + " " + restart
	line = strings.TrimRight(line, " ")
	if r.kind == rowField {
		if warn := e.fieldWarn(r.field, merged); warn != "" {
			line += "  ⚠ " + warn
		}
	}
	line = truncLine(line, width)
	if grey {
		return editorGrey.Render(line)
	}
	return line
}

// fieldCells returns the value and source cells of a setting, and whether
// the current file leaves it unset.
func (e *SettingsEditor) fieldCells(f config.Field) (value, src string, grey bool) {
	if v, ok := config.Lookup(e.objs[e.tab], f.Path); ok {
		return f.Format(v), "", false
	}
	if e.tab == tabProject {
		if v, ok := config.Lookup(e.objs[tabGlobal], f.Path); ok {
			return f.Format(v), "(global)", true
		}
	}
	return f.Default, "(default)", true
}

// applies reports whether f has any effect in view, and why not.
func (e *SettingsEditor) applies(f config.Field, view config.Settings) (bool, string) {
	if f.Applies == nil {
		return true, ""
	}
	return f.Applies(view, e.model)
}

// inputCell returns the value cell of the field in edit mode, w cells wide
// at most: the typed text with a cursor (its end kept when too long), a
// masked secret, or the choice between ◂ ▸.
func (e *SettingsEditor) inputCell(w int) string {
	ed := e.edit
	text := ed.buf
	if ed.field.Kind == config.FieldSecret {
		if text == "" {
			return editorAction.Render("type to replace")
		}
		text = strings.Repeat("•", utf8.RuneCountInString(text))
	}
	if !ed.typed() {
		return padCell("◂ "+text+" ▸", w)
	}
	if room := w - 1; ansi.StringWidth(text) > room {
		text = ansi.TruncateLeft(text, ansi.StringWidth(text)-room+1, "…")
	}
	return text + editorTabOn.Render(" ")
}

// modelCells returns the value and source cells of a model config row, and
// whether the current file leaves it unset. view is what the tab shows, with
// the pending edits: on Project a required field the global file sets
// counts; on Global only the global file counts.
func (e *SettingsEditor) modelCells(name string, view config.Settings) (value, src string, grey bool) {
	mc := view.ModelConfig[name]
	var parts []string
	for _, p := range []string{string(mc.Wire), mc.ModelName} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if incomplete(mc) {
		parts = append(parts, "incomplete")
	}
	value = strings.Join(parts, " · ")
	if e.tab != tabProject {
		return value, "", false
	}
	own, ok := config.Lookup(e.objs[tabProject], []string{"modelConfig", name})
	if !ok {
		return value, "(global)", true
	}
	if _, inGlobal := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", name}); !inGlobal {
		return value, "", false
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(own, &m)
	if len(m) == 1 {
		return value, "1 field overridden", false
	}
	return value, fmt.Sprintf("%d fields overridden", len(m)), false
}

// footerPairs returns the key and action pairs for footer line 1.
func (e *SettingsEditor) footerPairs() [][2]string {
	switch {
	case e.edit != nil:
		return [][2]string{{"Enter", "accept"}, {"Esc", "cancel edit"}}
	case e.naming != nil:
		return [][2]string{{"Enter", "accept"}, {"Esc", "cancel"}}
	case e.confirm:
		return [][2]string{{"y", "delete"}, {"n", "cancel"}}
	case e.askDiscard == askExternal:
		return [][2]string{{"y", "discard and open"}, {"n", "cancel"}}
	case e.askDiscard == askWizard:
		return [][2]string{{"y", "discard and run wizard"}, {"n", "cancel"}}
	case e.screen == screenSave:
		return [][2]string{{"←→", "choose"}, {"Enter", "confirm"}, {"Esc", "keep editing"}}
	}
	if e.objs[e.tab] == nil {
		return [][2]string{{"Tab", "switch file"}, {"Ctrl+E", "edit in $EDITOR"}, {"Esc", "close"}}
	}
	external := e.current().kind == rowField && e.current().field.Kind == config.FieldExternal
	if e.screen == screenModel {
		pairs := [][2]string{{"↑↓", "move"}, {"Enter", "edit"}, {"Del", "unset"}}
		if e.ownsModel() {
			pairs = append(pairs, [2]string{"n", "rename"}, [2]string{"x", "delete config"})
		}
		if external {
			pairs = append(pairs, [2]string{"Ctrl+E", "edit in $EDITOR"})
		}
		return append(pairs, [2]string{"Esc", "back"})
	}
	pairs := [][2]string{{"↑↓", "move"}, {"Tab", "switch file"}, {"Enter", "edit"}, {"Del", "unset"}, {"Ctrl+S", "save"}}
	if external {
		pairs = append(pairs, [2]string{"Ctrl+E", "edit in $EDITOR"})
	}
	return append(pairs, [2]string{"Esc", "close"})
}

// renderFooter returns footer line 1 (key pairs) and line 2 (the legend),
// each wrapped whole to width.
func (e *SettingsEditor) renderFooter(width int) []string {
	var items []string
	for _, p := range e.footerPairs() {
		items = append(items, editorKey.Render(p[0])+" "+editorAction.Render(p[1]))
	}
	var legend []string
	for _, l := range editorLegend {
		legend = append(legend, editorAction.Render(l))
	}
	return append(wrapItems(items, width), wrapItems(legend, width)...)
}

// wrapItems joins items with " │ " into lines no wider than width, never
// splitting an item. An item wider than width gets a line of its own and is
// cut.
func wrapItems(items []string, width int) []string {
	const sep = " │ "
	var lines []string
	cur := ""
	for _, it := range items {
		switch {
		case cur == "":
			cur = it
		case lipgloss.Width(cur+sep+it) <= width:
			cur += sep + it
		default:
			lines = append(lines, truncLine(cur, width))
			cur = it
		}
	}
	if cur != "" {
		lines = append(lines, truncLine(cur, width))
	}
	return lines
}

// padCell pads s with spaces to w cells, or cuts it to w cells with "…".
func padCell(s string, w int) string {
	return pad(ansi.Truncate(s, w, "…"), w)
}

// pad pads s with spaces to w cells. A longer s is kept whole.
func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// truncLine cuts s to width cells.
func truncLine(s string, width int) string {
	if width <= 0 || ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}
