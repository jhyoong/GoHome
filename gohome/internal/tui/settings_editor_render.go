package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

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

const (
	editorLabelW = 30
	editorValueW = 30
	editorSrcW   = 12
)

func valueWidth(width int) int {
	return min(editorValueW, max(width-(editorLabelW+editorSrcW+9), 8))
}

var editorLegend = []string{"⟳ applies after restart", "grey = not set in this file", "● unsaved"}

const minEditorBody = 3

func (e *SettingsEditor) Render(width int) []string {
	head := e.renderHeader(width)
	rule := []string{strings.Repeat("─", width)}
	prompt := e.promptLines(width)
	keys, legend := e.renderFooter(width)
	minBody := minEditorBody

	var body []string
	var save saveView
	cursorLine := -1
	if e.screen == screenSave {
		save = e.renderSave(width)
		body, minBody = save.lines(), save.minHeight()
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
		return slices.Concat(head, body, rule, prompt, keys, legend)
	}
	over := len(head) + min(len(body), minBody) + len(rule) + len(prompt) + len(keys) + len(legend) - e.maxH
	for _, part := range []struct {
		lines *[]string
		keep  int
	}{{&legend, 0}, {&keys, 1}, {&head, 1}, {&rule, 0}, {&head, 0}, {&keys, 0}, {&prompt, 0}} {
		over -= shrinkPart(part.lines, part.keep, over, width, cutLines)
	}
	e.viewH = max(e.maxH-len(head)-len(rule)-len(prompt)-len(keys)-len(legend), 1)
	if e.screen == screenSave {
		body = save.fit(e.viewH, width, &e.saveScroll)
	}
	e.scrollTo(cursorLine, len(body))
	if e.edit != nil && e.edit.err != "" && cursorLine+1 >= e.scroll+e.viewH && e.viewH > 1 {
		e.scroll++
	}
	end := min(e.scroll+e.viewH, len(body))
	return slices.Concat(head, body[e.scroll:end], rule, prompt, keys, legend)
}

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

func (e *SettingsEditor) renderHeader(width int) []string {
	tabs := ""
	for i, name := range fileNames {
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
		left = "Configuration › " + fileNames[e.tab] + " › Models › " + showLine(e.model) + "  "
	}
	if path := showLine(e.paths[e.tab]); path != "" && e.screen != screenSave {
		room := width - lipgloss.Width(left) - 2
		if room > 0 {
			path = ansi.Truncate(path, room, "…")
			left += strings.Repeat(" ", width-lipgloss.Width(left)-lipgloss.Width(path)) + path
		}
	}
	lines := []string{truncStyled(left, width), strings.Repeat("─", width)}
	if e.tab == tabProject && e.skipped != nil {
		text := showLine(fmt.Sprintf("⟳ This file was skipped at startup (%s). Fixes apply after restart.", e.skipped))
		for l := range strings.SplitSeq(ansi.Wordwrap(text, max(width-1, 1), ""), "\n") {
			lines = append(lines, editorBanner.Render(truncLine(" "+l, width)))
		}
	}
	return lines
}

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
		labelW, srcW = 20, max(editorSrcW, lipgloss.Width(src))
		valueW = min(valueW, max(width-(3+labelW+1+1+srcW+3), 8))
	}
	cell := padCell(value, valueW)
	if r.kind == rowField && selected && e.edit != nil {
		cell = padStyled(e.inputCell(valueW), valueW)
	}
	line := " " + marker + " " + padCell(label, labelW) + " " + cell + " " +
		pad(src, srcW) + " " + dot + " " + restart
	line = strings.TrimRight(line, " ")
	if r.kind == rowField {
		if warn := e.fieldWarn(r.field, merged); warn != "" {
			line += "  ⚠ " + showLine(warn)
		}
	}
	line = truncStyled(line, width)
	if grey {
		return editorGrey.Render(line)
	}
	return line
}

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

func (e *SettingsEditor) applies(f config.Field, view config.Settings) (bool, string) {
	if f.Applies == nil {
		return true, ""
	}
	return f.Applies(view, e.model)
}

func (e *SettingsEditor) inputCell(w int) string {
	ed := e.edit
	switch {
	case ed.secret && ed.buf == "":
		return editorAction.Render("type to replace")
	case !ed.typed():
		return padCell("◂ "+ed.buf+" ▸", w)
	}
	return ed.view(w)
}

func (e *SettingsEditor) modelCells(name string, view config.Settings) (value, src string, grey bool) {
	mc := view.ModelConfig[name]
	var parts []string
	for _, p := range []string{string(mc.Wire), mc.ModelName} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(mc.Missing()) > 0 {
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
		if e.stale {
			return [][2]string{{"r", "reload"}, {"←→", "choose"}, {"Enter", "confirm"}, {"Esc", "keep editing"}}
		}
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

func (e *SettingsEditor) renderFooter(width int) (keys, legend []string) {
	var items []string
	for _, p := range e.footerPairs() {
		items = append(items, editorKey.Render(p[0])+" "+editorAction.Render(p[1]))
	}
	var notes []string
	for _, l := range editorLegend {
		notes = append(notes, editorAction.Render(l))
	}
	return wrapItems(items, width), wrapItems(notes, width)
}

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
			lines = append(lines, truncStyled(cur, width))
			cur = it
		}
	}
	if cur != "" {
		lines = append(lines, truncStyled(cur, width))
	}
	return lines
}

func padCell(s string, w int) string { return padStyled(showLine(s), w) }

func padStyled(s string, w int) string {
	return pad(ansi.Truncate(s, w, "…"), w)
}

func shrinkPart(lines *[]string, keep, over, width int, cut func([]string, int, int) []string) (dropped int) {
	n := len(*lines)
	if over <= 0 || n <= keep {
		return 0
	}
	keep = max(n-over, keep)
	*lines = cut(*lines, keep, width)
	return n - keep
}

func cutLines(lines []string, room, width int) []string {
	if room <= 0 || room >= len(lines) {
		return lines[:min(max(room, 0), len(lines))]
	}
	kept := slices.Clone(lines[:room])
	kept[room-1] = ansi.Truncate(kept[room-1], max(width-2, 0), "") + " …"
	return kept
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

func truncLine(s string, width int) string { return truncStyled(showLine(s), width) }

func truncStyled(s string, width int) string {
	if width <= 0 || ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}
