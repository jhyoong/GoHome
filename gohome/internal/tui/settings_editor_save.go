package tui

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const (
	saveButtonSave = iota
	saveButtonDiscard
	saveButtonKeep
)

var saveButtons = []string{"Save", "Discard changes", "Keep editing"}

type change struct {
	label    string
	old, new string
	restart  bool
	group    string
}

func (e *SettingsEditor) openSave() {
	e.screen = screenSave
	e.saveButton = saveButtonSave
	e.saveErr = ""
	e.stale = false
	e.saveScroll = scrollState{}
}

func (e *SettingsEditor) handleSave(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "left":
		e.saveButton = max(e.saveButton-1, 0)
	case "right":
		e.saveButton = min(e.saveButton+1, len(saveButtons)-1)
	case "r":
		if e.stale {
			e.reload()
		}
	case "esc":
		e.screen = screenMain
	case "enter":
		switch e.saveButton {
		case saveButtonSave:
			return e.save()
		case saveButtonDiscard:
			e.discard()
			e.screen = screenMain
			e.close()
		default:
			e.screen = screenMain
		}
	default:
		e.saveScroll.handleKey(msg.String())
	}
	return nil
}

func (e *SettingsEditor) save() tea.Cmd {
	e.saveScroll = scrollState{}
	e.saveErr = e.checkDisk()
	if e.stale = e.saveErr != ""; e.stale {
		return nil
	}
	var err error
	if e.skipped != nil && !e.dirty(tabProject) {
		_, err = config.CheckGlobal(e.objs[tabGlobal])
	} else {
		_, err = config.CheckObjects(e.objs[tabGlobal], e.objs[tabProject])
	}
	if err != nil {
		e.saveErr = err.Error()
		return nil
	}
	e.wrote = [2]bool{}
	for tab := tabGlobal; tab <= tabProject; tab++ {
		if !e.dirty(tab) {
			continue
		}
		written, err := config.WriteObject(e.paths[tab], e.objs[tab])
		if err != nil {
			e.saveErr = err.Error()
			if e.wrote[tabGlobal] {
				return e.saved()
			}
			return nil
		}
		e.wrote[tab] = true
		e.orig[tab] = config.CloneObject(e.objs[tab])
		e.data[tab] = written
		e.removed[tab] = nil
	}
	e.screen = screenMain
	cmd := e.saved()
	e.close()
	return cmd
}

func (e *SettingsEditor) saved() tea.Cmd {
	if e.opts.OnSaved == nil {
		return nil
	}
	return e.opts.OnSaved()
}

func (e *SettingsEditor) discard() {
	for tab := range e.objs {
		if e.orig[tab] != nil {
			e.objs[tab] = config.CloneObject(e.orig[tab])
		}
		e.removed[tab] = nil
	}
	if e.screen == screenModel {
		e.closeModel()
	}
	e.cursor = max(min(e.cursor, len(e.rows())-1), 0)
}

func (e *SettingsEditor) close() {
	if e.opts.OnClose != nil {
		e.opts.OnClose()
	}
}

type ask struct {
	question, yes string
	do            func() tea.Cmd
}

func (e *SettingsEditor) askDiscard(before, yes string, do func() tea.Cmd) {
	e.ask = &ask{"Discard unsaved changes and " + before, "discard and " + yes, func() tea.Cmd {
		e.discard()
		return do()
	}}
}

func (e *SettingsEditor) external() tea.Cmd {
	if e.anyDirty() {
		e.askDiscard("open $EDITOR", "open", e.external)
		return nil
	}
	if e.opts.OnExternal == nil {
		return nil
	}
	return e.opts.OnExternal(e.paths[e.tab])
}

func (e *SettingsEditor) wizard() tea.Cmd {
	if e.anyDirty() {
		e.askDiscard("run the setup wizard", "run wizard", e.wizard)
	} else if e.opts.OnWizard != nil {
		e.opts.OnWizard()
	}
	return nil
}

func (e *SettingsEditor) handleAsk(msg tea.KeyPressMsg) tea.Cmd {
	do := e.ask.do
	switch msg.String() {
	case "y":
		e.ask = nil
		return do()
	case "n", "esc":
		e.ask = nil
	}
	return nil
}

func (e *SettingsEditor) changes(tab int) []change {
	var out []change
	add := func(f config.Field, path []string, group string) {
		if !e.changed(tab, path) {
			return
		}
		c := change{label: strings.Join(path, "."), restart: f.Restart, group: group}
		c.old = formatOrUnset(f, e.orig[tab], path)
		c.new = formatOrUnset(f, e.objs[tab], path)
		if c.new == "(unset)" && len(path) > 2 && slices.Contains(e.removed[tab], c.label) && e.hasModel(tab, path[1]) {
			c.new = "(removed)"
		}
		out = append(out, c)
	}
	for _, f := range e.fields {
		add(f, f.Path, f.Label)
	}
	for _, name := range changedModels(e.orig[tab], e.objs[tab]) {
		entry := []string{"modelConfig", name}
		_, before := config.Lookup(e.orig[tab], entry)
		_, after := config.Lookup(e.objs[tab], entry)
		group := strings.Join(entry, ".")
		if before != after {
			c := change{label: group, old: "(unset)", new: "added", group: group}
			if before {
				c.old, c.new = "set", "(unset)"
			}
			out = append(out, c)
		}
		for _, f := range config.ModelFields() {
			add(f, append(slices.Clone(entry), f.Path...), group)
		}
	}
	return out
}

func (e *SettingsEditor) hasModel(tab int, name string) bool {
	_, ok := config.Lookup(e.objs[tab], []string{"modelConfig", name})
	return ok
}

func changedModels(a, b map[string]json.RawMessage) []string {
	names := slices.DeleteFunc(modelNamesIn(a, b), func(name string) bool {
		x, _ := config.Lookup(a, []string{"modelConfig", name})
		y, _ := config.Lookup(b, []string{"modelConfig", name})
		return jsonEqual(x, y)
	})
	sort.Strings(names)
	return names
}

func formatOrUnset(f config.Field, obj map[string]json.RawMessage, path []string) string {
	v, ok := config.Lookup(obj, path)
	if !ok {
		return "(unset)"
	}
	return f.Format(v)
}

func (e *SettingsEditor) renderSave(width int) saveView {
	var v saveView
	var now, later []string
	for tab := tabGlobal; tab <= tabProject; tab++ {
		cs := e.changes(tab)
		if len(cs) == 0 && !e.dirty(tab) {
			continue
		}
		v.list = append(v.list, truncLine("  "+fileNames[tab]+"  "+e.paths[tab], width))
		for _, c := range cs {
			v.changes = append(v.changes, len(v.list))
			v.list = append(v.list, truncLine("    "+c.label+"  "+c.old+" → "+c.new, width))
			list := &now
			if c.restart {
				list = &later
			}
			if !slices.Contains(*list, c.group) {
				*list = append(*list, c.group)
			}
		}
		v.list = append(v.list, "")
	}
	if len(now) > 0 {
		v.list = append(v.list, truncLine("  Applies now: "+strings.Join(now, ", "), width))
	}
	if len(later) > 0 {
		v.list = append(v.list, truncLine("  After restart: "+strings.Join(later, ", "), width))
	}
	if e.saveErr != "" {
		for _, l := range WrapText("✗ "+showLine(e.saveErr), max(width-4, 10)) {
			v.messages = append(v.messages, editorErrText.Render("  "+l))
		}
	}
	row := " "
	for i, b := range saveButtons {
		if i > 0 && lipgloss.Width(row)+len(b)+5 > width {
			v.buttons = append(v.buttons, strings.TrimRight(row, " "))
			row = " "
		}
		if i == e.saveButton {
			row += " " + editorTabOn.Render("[ "+b+" ]")
		} else {
			row += "   " + b + "  "
		}
	}
	v.buttons = append(v.buttons, truncStyled(strings.TrimRight(row, " "), width))
	return v
}
