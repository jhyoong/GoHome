package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

var requiredModelFields = []string{"wire", "baseURL", "modelName", "contextWindow"}

type nameEdit struct {
	lineInput
	old string
	err string
}

func (e *SettingsEditor) openModel(name string) {
	e.mainCursor = e.cursor
	e.screen = screenModel
	e.model = name
	e.scroll = 0
	e.cursor = e.firstRow()
}

func (e *SettingsEditor) closeModel() {
	e.screen = screenMain
	e.scroll = 0
	rows := e.rows()
	e.cursor = min(e.mainCursor, len(rows)-1)
	for i, r := range rows {
		if r.kind == rowModel && r.text == e.model {
			e.cursor = i
		}
	}
	e.model = ""
	if e.current().kind == rowHeading {
		e.move(1)
	}
}

func (e *SettingsEditor) modelPath(path ...string) []string {
	return append([]string{"modelConfig", e.model}, path...)
}

func (e *SettingsEditor) ownsModel() bool {
	_, ok := config.Lookup(e.objs[e.tab], e.modelPath())
	return ok
}

func (e *SettingsEditor) modelWire() config.Wire {
	return e.view().ModelConfig[e.model].Wire
}

func (e *SettingsEditor) modelRows() []settingsRow {
	wire := e.modelWire()
	var rows []settingsRow
	group := ""
	for _, f := range config.ModelFields() {
		if f.Wires != nil && !slices.Contains(f.Wires, wire) {
			continue
		}
		if f.Group != group {
			group = f.Group
			rows = append(rows, settingsRow{kind: rowHeading, text: group})
		}
		f.Path = e.modelPath(f.Path...)
		rows = append(rows, settingsRow{kind: rowField, field: f, restart: f.Restart})
	}
	return rows
}

func (e *SettingsEditor) handleModel(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "up":
		e.move(-1)
	case "down":
		e.move(1)
	case "pgup":
		e.move(-max(e.viewH-1, 1))
	case "pgdown":
		e.move(max(e.viewH-1, 1))
	case "enter":
		e.startEdit()
	case "delete":
		e.unset()
	case "n":
		if e.ownsModel() {
			e.naming = &nameEdit{old: e.model, lineInput: lineInput{buf: e.model}}
		}
	case "x":
		e.confirm = e.ownsModel()
	case "esc":
		e.closeModel()
	}
}

func (e *SettingsEditor) handleConfirm(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "y":
		config.DeleteValue(e.objs[e.tab], e.modelPath())
		delete(e.renamed[e.tab], e.model)
		e.confirm = false
		e.closeModel()
	case "n", "esc":
		e.confirm = false
	}
}

func (e *SettingsEditor) handleName(msg tea.KeyPressMsg) {
	ne := e.naming
	switch msg.String() {
	case "esc":
		e.naming = nil
	case "backspace":
		ne.backspace()
		ne.err = ""
	case "enter":
		name := strings.TrimSpace(ne.buf)
		if err := e.checkName(name); err != nil {
			ne.err = err.Error()
			return
		}
		e.naming = nil
		if ne.old != "" {
			e.renameModel(ne.old, name)
			return
		}
		config.SetValue(e.objs[e.tab], []string{"modelConfig", name}, json.RawMessage("{}"))
		e.openModel(name)
	default:
		if t := typedText(msg); t != "" {
			ne.add(t)
			ne.err = ""
		}
	}
}

func (e *SettingsEditor) checkName(name string) error {
	switch {
	case name == "":
		return errors.New("must not be empty")
	case strings.Contains(name, "."):
		return errors.New(`must not contain "."`)
	case slices.Contains(modelNamesIn(e.objs[:]...), name):
		return fmt.Errorf("%q already exists", name)
	}
	return nil
}

var modelRefs = [][]string{{"defaultModel"}, {"autoMode", "model"}}

func (e *SettingsEditor) renameModel(old, name string) {
	obj := e.objs[e.tab]
	v, _ := config.Lookup(obj, []string{"modelConfig", old})
	config.DeleteValue(obj, []string{"modelConfig", old})
	config.SetValue(obj, []string{"modelConfig", name}, v)
	ref, _ := json.Marshal(name)
	for _, p := range modelRefs {
		if cur, ok := config.Lookup(obj, p); ok {
			var s string
			if json.Unmarshal(cur, &s) == nil && s == old {
				config.SetValue(obj, p, ref)
			}
		}
	}
	e.noteRename(old, name)
	e.model = name
}

func (e *SettingsEditor) afterChange(f config.Field) {
	if e.screen != screenModel || f.Label != "wire" {
		return
	}
	wire := e.modelWire()
	if wire == "" {
		return
	}
	for _, mf := range config.ModelFields() {
		if mf.Wires == nil || slices.Contains(mf.Wires, wire) {
			continue
		}
		path := e.modelPath(mf.Path...)
		if _, ok := config.Lookup(e.objs[e.tab], path); !ok {
			continue
		}
		config.DeleteValue(e.objs[e.tab], path)
		if key := strings.Join(path, "."); !slices.Contains(e.removed[e.tab], key) {
			e.removed[e.tab] = append(e.removed[e.tab], key)
		}
	}
}

func (e *SettingsEditor) required(f config.Field) bool {
	if e.screen != screenModel || !slices.Contains(requiredModelFields, f.Label) {
		return false
	}
	_, inGlobal := config.Lookup(e.objs[tabGlobal], f.Path)
	_, inProject := config.Lookup(e.objs[tabProject], f.Path)
	return !inGlobal && (e.tab == tabGlobal || !inProject)
}

func incomplete(mc config.ModelConfig) bool {
	return mc.Wire == "" || mc.BaseURL == "" || mc.ModelName == "" || mc.ContextWindow == 0
}

func (e *SettingsEditor) promptLines(width int) []string {
	switch {
	case e.naming != nil:
		label := " Name for the new model config: "
		if e.naming.old != "" {
			label = " New name for " + e.naming.old + ": "
		}
		lines := []string{truncLine(label+e.naming.view(max(width-ansi.StringWidth(label), 8)), width)}
		if e.naming.err != "" {
			lines = append(lines, editorErrText.Render(truncLine(" ✗ "+e.naming.err, width)))
		}
		return lines
	case e.confirm:
		return []string{truncLine(" Delete "+e.model+" from this file? y/n", width)}
	case e.askDiscard == askExternal:
		return []string{truncLine(" Discard unsaved changes and open $EDITOR? y/n", width)}
	case e.askDiscard == askWizard:
		return []string{truncLine(" Discard unsaved changes and run the setup wizard? y/n", width)}
	}
	return nil
}
