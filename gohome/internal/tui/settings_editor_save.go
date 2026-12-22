package tui

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// Save dialog buttons, chosen with ←→.
const (
	saveButtonSave = iota
	saveButtonDiscard
	saveButtonKeep
)

var saveButtons = []string{"Save", "Discard changes", "Keep editing"}

// change is one line of the save dialog.
type change struct {
	label    string // dotted key path
	old, new string // shown values; "(unset)" when absent
	restart  bool   // applies after a restart
	group    string // the name in "Applies now" or "After restart"
}

// openSave shows the save dialog.
func (e *SettingsEditor) openSave() {
	e.screen = screenSave
	e.saveButton = saveButtonSave
	e.saveErr = ""
}

// handleSave handles a key in the save dialog.
func (e *SettingsEditor) handleSave(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "left":
		e.saveButton = max(e.saveButton-1, 0)
	case "right":
		e.saveButton = min(e.saveButton+1, len(saveButtons)-1)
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
	}
	return nil
}

// save checks both pending objects together and writes the changed files,
// global first. On an error nothing more is written and the dialog shows it.
// When the global file was written before the error, OnSaved still runs, so
// the running settings match the files. A project file skipped at startup
// with no pending edits is left out of the check, as startup leaves it out.
func (e *SettingsEditor) save() tea.Cmd {
	var err error
	if e.skipped != nil && !e.dirty(tabProject) {
		_, err = config.CheckGlobal(e.pending(tabGlobal))
	} else {
		_, err = config.CheckObjects(e.pending(tabGlobal), e.pending(tabProject))
	}
	if err != nil {
		e.saveErr = err.Error()
		return nil
	}
	wrote := false
	e.wrote = [2]bool{}
	for tab := tabGlobal; tab <= tabProject; tab++ {
		if !e.dirty(tab) {
			continue
		}
		if err := config.WriteObject(e.paths[tab], e.pending(tab)); err != nil {
			e.saveErr = err.Error()
			if wrote {
				return e.saved()
			}
			return nil
		}
		wrote = true
		e.wrote[tab] = true
		e.orig[tab] = config.CloneObject(e.pending(tab))
		e.removed[tab] = nil
	}
	e.screen = screenMain
	cmd := e.saved()
	e.close()
	return cmd
}

// saved calls OnSaved.
func (e *SettingsEditor) saved() tea.Cmd {
	if e.opts.OnSaved == nil {
		return nil
	}
	return e.opts.OnSaved()
}

// discard drops every pending edit.
func (e *SettingsEditor) discard() {
	for tab := range e.objs {
		if e.orig[tab] != nil {
			e.objs[tab] = config.CloneObject(e.orig[tab])
		}
		e.removed[tab] = nil
	}
}

// close calls OnClose.
func (e *SettingsEditor) close() {
	if e.opts.OnClose != nil {
		e.opts.OnClose()
	}
}

// What askDiscard asks about.
const (
	askExternal = "external" // open $EDITOR
	askWizard   = "wizard"   // run the setup wizard
)

// external opens the current tab's file in $EDITOR, after asking to discard
// pending edits when there are any.
func (e *SettingsEditor) external() tea.Cmd {
	if e.dirty(tabGlobal) || e.dirty(tabProject) {
		e.askDiscard = askExternal
		return nil
	}
	if e.opts.OnExternal == nil {
		return nil
	}
	return e.opts.OnExternal(e.paths[e.tab])
}

// wizard runs the setup wizard, after asking to discard pending edits when
// there are any.
func (e *SettingsEditor) wizard() {
	if e.dirty(tabGlobal) || e.dirty(tabProject) {
		e.askDiscard = askWizard
		return
	}
	if e.opts.OnWizard != nil {
		e.opts.OnWizard()
	}
}

// handleAskDiscard handles a key while asking whether to discard pending
// edits and open $EDITOR or the wizard.
func (e *SettingsEditor) handleAskDiscard(msg tea.KeyPressMsg) tea.Cmd {
	ask := e.askDiscard
	switch msg.String() {
	case "y":
		e.askDiscard = ""
		e.discard()
		if ask == askWizard {
			e.wizard()
			return nil
		}
		return e.external()
	case "n", "esc":
		e.askDiscard = ""
	}
	return nil
}

// changes returns the changed values of tab, top-level settings first, then
// the model configs by name.
func (e *SettingsEditor) changes(tab int) []change {
	var out []change
	add := func(f config.Field, path []string, group string) {
		if !e.changed(tab, path) {
			return
		}
		c := change{label: strings.Join(path, "."), restart: f.Restart, group: group}
		c.old = formatOrUnset(f, e.orig[tab], path)
		c.new = formatOrUnset(f, e.pending(tab), path)
		if c.new == "(unset)" && len(path) > 2 && slices.Contains(e.removed[tab], c.label) && e.hasModel(tab, path[1]) {
			c.new = "(removed)"
		}
		out = append(out, c)
	}
	for _, f := range e.fields {
		add(f, f.Path, f.Label)
	}
	for _, name := range changedModels(e.orig[tab], e.pending(tab)) {
		entry := []string{"modelConfig", name}
		_, before := config.Lookup(e.orig[tab], entry)
		_, after := config.Lookup(e.pending(tab), entry)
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

// hasModel reports whether tab's pending object has a model config name.
func (e *SettingsEditor) hasModel(tab int, name string) bool {
	_, ok := config.Lookup(e.pending(tab), []string{"modelConfig", name})
	return ok
}

// changedModels returns the sorted names of the model configs in a or b
// whose entries differ.
func changedModels(a, b map[string]json.RawMessage) []string {
	var names []string
	for _, obj := range []map[string]json.RawMessage{a, b} {
		v, _ := config.Lookup(obj, []string{"modelConfig"})
		var m map[string]json.RawMessage
		_ = json.Unmarshal(v, &m)
		for name := range m {
			x, _ := config.Lookup(a, []string{"modelConfig", name})
			y, _ := config.Lookup(b, []string{"modelConfig", name})
			if !jsonEqual(x, y) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names
}

// formatOrUnset formats the value at path in obj, or "(unset)".
func formatOrUnset(f config.Field, obj map[string]json.RawMessage, path []string) string {
	v, ok := config.Lookup(obj, path)
	if !ok {
		return "(unset)"
	}
	return f.Format(v)
}

// renderSave returns the body of the save dialog and the index of the
// buttons line.
func (e *SettingsEditor) renderSave(width int) ([]string, int) {
	var lines []string
	var now, later []string
	for tab := tabGlobal; tab <= tabProject; tab++ {
		cs := e.changes(tab)
		if len(cs) == 0 && !e.dirty(tab) {
			continue
		}
		lines = append(lines, truncLine("  "+[]string{"Global", "Project"}[tab]+"  "+e.paths[tab], width))
		for _, c := range cs {
			lines = append(lines, truncLine("    "+c.label+"  "+c.old+" → "+c.new, width))
			list := &now
			if c.restart {
				list = &later
			}
			if !slices.Contains(*list, c.group) {
				*list = append(*list, c.group)
			}
		}
		lines = append(lines, "")
	}
	if len(now) > 0 {
		lines = append(lines, truncLine("  Applies now: "+strings.Join(now, ", "), width))
	}
	if len(later) > 0 {
		lines = append(lines, truncLine("  After restart: "+strings.Join(later, ", "), width))
	}
	if e.saveErr != "" {
		lines = append(lines, "")
		for _, l := range WrapText("✗ "+e.saveErr, max(width-4, 10)) {
			lines = append(lines, editorErrText.Render("  "+l))
		}
	}
	var buttons []string
	for i, b := range saveButtons {
		if i == e.saveButton {
			buttons = append(buttons, editorTabOn.Render("[ "+b+" ]"))
		} else {
			buttons = append(buttons, "  "+b+"  ")
		}
	}
	lines = append(lines, "", truncLine(strings.TrimRight("  "+strings.Join(buttons, " "), " "), width))
	return lines, len(lines) - 1
}
