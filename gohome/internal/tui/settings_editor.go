package tui

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type ConfigFiles struct {
	GlobalPath, ProjectPath string
	Global, Project         map[string]json.RawMessage
	GlobalData, ProjectData []byte
	GlobalErr, ProjectErr   error
	ProjectSkipped          error
}

type SettingsEditorOptions struct {
	OnClose      func()
	OnSaved      func() tea.Cmd
	OnWizard     func()
	OnExternal   func(path string) tea.Cmd
	Env          func(string) string
	ThemeChoices []string
}

type editorScreen int

const (
	screenMain editorScreen = iota
	screenModel
	screenSave
)

const (
	tabGlobal  = 0
	tabProject = 1
)

type rowKind int

const (
	rowHeading rowKind = iota
	rowModel
	rowAddModel
	rowField
	rowWizard
)

type settingsRow struct {
	kind    rowKind
	text    string
	field   config.Field
	restart bool
}

func (r settingsRow) path() []string {
	switch r.kind {
	case rowField:
		return r.field.Path
	case rowModel:
		return []string{"modelConfig", r.text}
	}
	return nil
}

func (r settingsRow) id() string {
	if r.kind == rowField {
		return r.field.Label
	}
	return strconv.Itoa(int(r.kind)) + ":" + r.text
}

type SettingsEditor struct {
	opts   SettingsEditorOptions
	fields []config.Field

	paths   [2]string
	errs    [2]error
	skipped error

	tab  int
	objs [2]map[string]json.RawMessage
	orig [2]map[string]json.RawMessage
	data [2][]byte

	cursor int
	scroll int
	maxH   int
	viewH  int

	screen editorScreen
	edit   *fieldEdit

	model      string
	mainCursor int
	naming     *nameEdit
	confirm    bool
	removed    [2][]string

	saveButton int
	saveErr    string
	stale      bool
	saveScroll scrollState
	wrote      [2]bool
	askDiscard string
}

func NewSettingsEditor(files ConfigFiles, opts SettingsEditorOptions) *SettingsEditor {
	if opts.Env == nil {
		opts.Env = os.Getenv
	}
	e := &SettingsEditor{
		opts:    opts,
		paths:   [2]string{files.GlobalPath, files.ProjectPath},
		errs:    [2]error{files.GlobalErr, files.ProjectErr},
		data:    [2][]byte{files.GlobalData, files.ProjectData},
		skipped: files.ProjectSkipped,
		viewH:   10,
	}
	for _, f := range config.SettingsFields() {
		if f.Kind == config.FieldColor {
			f.Choices = opts.ThemeChoices
		}
		e.fields = append(e.fields, f)
	}
	for i, obj := range []map[string]json.RawMessage{files.Global, files.Project} {
		if obj == nil && e.errs[i] == nil {
			obj = map[string]json.RawMessage{}
		}
		e.orig[i] = obj
		if obj != nil {
			e.objs[i] = config.CloneObject(obj)
		}
	}
	e.cursor = e.firstRow()
	return e
}

func (e *SettingsEditor) SetMaxH(h int) { e.maxH = h }

func (e *SettingsEditor) HandlePaste(text string) {
	switch {
	case e.naming != nil:
		e.naming.add(text)
		e.naming.err = ""
	default:
		e.addEditText(text)
	}
}

func (e *SettingsEditor) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case e.screen == screenSave:
		return e.handleSave(msg)
	case e.askDiscard != "":
		return e.handleAskDiscard(msg)
	case e.naming != nil:
		e.handleName(msg)
		return nil
	case e.confirm:
		e.handleConfirm(msg)
		return nil
	case e.edit != nil:
		e.handleEdit(msg)
		return nil
	case msg.String() == "ctrl+e",
		msg.String() == "enter" && e.current().kind == rowField && e.current().field.Kind == config.FieldExternal:
		return e.external()
	case e.screen == screenModel:
		e.handleModel(msg)
		return nil
	}
	switch msg.String() {
	case "up":
		e.move(-1)
	case "down":
		e.move(1)
	case "pgup":
		e.page(-1)
	case "pgdown":
		e.page(1)
	case "tab", "shift+tab":
		e.switchTab()
	case "enter":
		switch r := e.current(); r.kind {
		case rowWizard:
			e.wizard()
		case rowModel:
			e.openModel(r.text)
		case rowAddModel:
			e.naming = &nameEdit{}
		default:
			e.startEdit()
		}
	case "delete":
		e.unset()
	case "ctrl+s":
		if e.dirty(tabGlobal) || e.dirty(tabProject) {
			e.openSave()
		}
	case "esc":
		if e.dirty(tabGlobal) || e.dirty(tabProject) {
			e.openSave()
		} else {
			e.close()
		}
	}
	return nil
}

func (e *SettingsEditor) move(n int) {
	rows := e.rows()
	step := 1
	if n < 0 {
		step, n = -1, -n
	}
	for i := e.cursor; n > 0; {
		i += step
		if i < 0 || i >= len(rows) {
			return
		}
		if rows[i].kind != rowHeading {
			e.cursor = i
			n--
		}
	}
}

func (e *SettingsEditor) page(step int) {
	rows := e.rows()
	if len(rows) == 0 {
		return
	}
	to := min(max(e.cursor+step*max(e.viewH-1, 1), 0), len(rows)-1)
	for to != e.cursor && rows[to].kind == rowHeading {
		to -= step
	}
	if to == e.cursor {
		e.move(step)
		return
	}
	e.cursor = to
}

func (e *SettingsEditor) switchTab() {
	id := e.current().id()
	e.tab = 1 - e.tab
	e.scroll = 0
	e.cursor = e.firstRow()
	for i, r := range e.rows() {
		if r.kind != rowHeading && r.id() == id {
			e.cursor = i
		}
	}
}

func (e *SettingsEditor) firstRow() int {
	for i, r := range e.rows() {
		if r.kind != rowHeading {
			return i
		}
	}
	return 0
}

func (e *SettingsEditor) current() settingsRow {
	rows := e.rows()
	if e.cursor < 0 || e.cursor >= len(rows) {
		return settingsRow{kind: rowHeading}
	}
	return rows[e.cursor]
}

func (e *SettingsEditor) rows() []settingsRow {
	if e.objs[e.tab] == nil {
		return nil
	}
	if e.screen == screenModel {
		return e.modelRows()
	}
	rows := []settingsRow{{kind: rowHeading, text: "MODELS"}}
	for _, name := range e.modelNames() {
		rows = append(rows, settingsRow{kind: rowModel, text: name})
	}
	rows = append(rows, settingsRow{kind: rowAddModel, text: "+ Add model config"})
	for i, f := range e.fields {
		if i == 0 || e.fields[i-1].Group != f.Group {
			restart := true
			for _, g := range e.fields[i:] {
				if g.Group != f.Group {
					break
				}
				restart = restart && g.Restart
			}
			rows = append(rows, settingsRow{kind: rowHeading, text: f.Group, restart: restart})
		}
		rows = append(rows, settingsRow{kind: rowField, field: f, restart: f.Restart})
	}
	if e.errs[tabGlobal] != nil {
		return rows
	}
	return append(rows, settingsRow{kind: rowWizard, text: "Run setup wizard"})
}

func (e *SettingsEditor) modelNames() []string {
	names := modelNamesIn(e.objs[:e.tab+1]...)
	sort.Strings(names)
	return names
}

func modelNamesIn(objs ...map[string]json.RawMessage) []string {
	var names []string
	for _, obj := range objs {
		v, _ := config.Lookup(obj, []string{"modelConfig"})
		var m map[string]json.RawMessage
		_ = json.Unmarshal(v, &m)
		for name := range m {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

func (e *SettingsEditor) view() config.Settings {
	var project map[string]json.RawMessage
	if e.tab == tabProject {
		project = e.objs[tabProject]
	}
	s, err := config.Decode(e.objs[tabGlobal], project)
	if err != nil {
		s, _ = config.Decode(nil, nil)
	}
	return s
}

func (e *SettingsEditor) merged() config.Settings {
	s, err := config.Decode(e.objs[tabGlobal], e.objs[tabProject])
	if err != nil {
		s, _ = config.Decode(nil, nil)
	}
	return s
}

func (e *SettingsEditor) changed(tab int, path []string) bool {
	a, _ := config.Lookup(e.objs[tab], path)
	b, _ := config.Lookup(e.orig[tab], path)
	return !jsonEqual(a, b)
}

func (e *SettingsEditor) dirty(tab int) bool {
	a, _ := json.Marshal(e.pending(tab))
	b, _ := json.Marshal(e.orig[tab])
	return !jsonEqual(a, b)
}

func jsonEqual(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}
