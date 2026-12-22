package tui

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// ConfigFiles is what the settings editor reads: the two settings files as
// raw objects.
type ConfigFiles struct {
	GlobalPath, ProjectPath string
	Global, Project         map[string]json.RawMessage // nil when the file failed to read
	GlobalErr, ProjectErr   error                      // read/parse error: tab shows it, only Ctrl+E works
	ProjectSkipped          error                      // project file skipped at startup: banner, still editable
}

// SettingsEditorOptions holds the editor's callbacks and environment.
type SettingsEditorOptions struct {
	OnClose      func()
	OnSaved      func() tea.Cmd            // after a successful write
	OnWizard     func()                    // the "Run setup wizard" row
	OnExternal   func(path string) tea.Cmd // Ctrl+E: open the file in $EDITOR
	Env          func(string) string       // nil means os.Getenv
	ThemeChoices []string                  // sorted style.Presets names
}

// editorScreen is the screen the settings editor shows.
type editorScreen int

const (
	screenMain  editorScreen = iota // the list of settings
	screenModel                     // the fields of one model config
	screenSave                      // the save dialog
)

// Tabs.
const (
	tabGlobal  = 0
	tabProject = 1
)

// rowKind is the kind of a row on the main screen.
type rowKind int

const (
	rowHeading  rowKind = iota // a group heading; never selected
	rowModel                   // a model config
	rowAddModel                // "+ Add model config"
	rowField                   // a setting
	rowWizard                  // "Run setup wizard"
)

// settingsRow is one row of the main screen.
type settingsRow struct {
	kind  rowKind
	text  string       // heading text, or the model name
	field config.Field // rowField only
	// restart marks a field that applies after a restart, or a heading whose
	// fields all do.
	restart bool
}

// path returns the key path the row edits, or nil.
func (r settingsRow) path() []string {
	switch r.kind {
	case rowField:
		return r.field.Path
	case rowModel:
		return []string{"modelConfig", r.text}
	}
	return nil
}

// id names the row the same way on both tabs.
func (r settingsRow) id() string {
	if r.kind == rowField {
		return r.field.Label
	}
	return strconv.Itoa(int(r.kind)) + ":" + r.text
}

// SettingsEditor edits the global and project settings files field by field.
type SettingsEditor struct {
	opts   SettingsEditorOptions
	fields []config.Field // config.SettingsFields with the theme choices filled in

	paths   [2]string
	errs    [2]error
	skipped error

	tab  int                           // tabGlobal or tabProject
	objs [2]map[string]json.RawMessage // pending
	orig [2]map[string]json.RawMessage // as read

	cursor int // index into rows()
	scroll int // first visible body line
	maxH   int
	// viewH is the body height of the last Render, used for PgUp/PgDn.
	viewH int

	screen editorScreen
	edit   *fieldEdit // the field being edited, or nil

	model      string      // the model config screenModel shows
	mainCursor int         // the main screen's cursor while screenModel is open
	naming     *nameEdit   // the name being typed for a new or renamed model config, or nil
	confirm    bool        // asking whether to delete the model config
	removed    [2][]string // per tab, the dotted key paths a wire change removed

	saveButton int     // the selected save dialog button
	saveErr    string  // why the last save failed, or ""
	wrote      [2]bool // per tab, whether the last save wrote the file
	askDiscard string  // asking whether to discard pending edits: askExternal or askWizard, or ""
}

// NewSettingsEditor returns an editor for files.
func NewSettingsEditor(files ConfigFiles, opts SettingsEditorOptions) *SettingsEditor {
	if opts.Env == nil {
		opts.Env = os.Getenv
	}
	e := &SettingsEditor{
		opts:    opts,
		paths:   [2]string{files.GlobalPath, files.ProjectPath},
		errs:    [2]error{files.GlobalErr, files.ProjectErr},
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

// SetMaxH sets the most lines Render returns. 0 means no limit.
func (e *SettingsEditor) SetMaxH(h int) { e.maxH = h }

// HandlePaste adds pasted text to the input in edit mode or to the name
// being typed. Every input is one line, so line breaks are dropped and
// surrounding space is trimmed.
func (e *SettingsEditor) HandlePaste(text string) {
	text = strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(text))
	if e.naming != nil {
		e.naming.buf += text
		e.naming.err = ""
		return
	}
	e.addEditText(text)
}

// HandleInput handles a key on the current screen.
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
		e.move(-max(e.viewH-1, 1))
	case "pgdown":
		e.move(max(e.viewH-1, 1))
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

// move moves the cursor by n selectable rows, stopping at the ends.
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

// switchTab shows the other file and keeps the same row selected when it
// is there.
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

// firstRow returns the index of the first selectable row.
func (e *SettingsEditor) firstRow() int {
	for i, r := range e.rows() {
		if r.kind != rowHeading {
			return i
		}
	}
	return 0
}

// current returns the selected row, or a zero row.
func (e *SettingsEditor) current() settingsRow {
	rows := e.rows()
	if e.cursor < 0 || e.cursor >= len(rows) {
		return settingsRow{kind: rowHeading}
	}
	return rows[e.cursor]
}

// rows returns the rows of the current screen for the current tab, or none
// when the tab's file could not be read.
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
	return append(rows, settingsRow{kind: rowWizard, text: "Run setup wizard"})
}

// modelNames returns the model config names the tab shows, sorted: the
// global file's on Global, both files' on Project.
func (e *SettingsEditor) modelNames() []string {
	names := modelNamesIn(e.objs[:e.tab+1]...)
	sort.Strings(names)
	return names
}

// modelNamesIn returns the model config names of objs, each once.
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

// view returns the settings the current tab shows: the global file alone on
// Global, both merged on Project. A file that does not decode counts as
// empty.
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

// merged returns both files merged with the pending edits.
func (e *SettingsEditor) merged() config.Settings {
	s, err := config.Decode(e.objs[tabGlobal], e.objs[tabProject])
	if err != nil {
		s, _ = config.Decode(nil, nil)
	}
	return s
}

// changed reports whether the value at path in tab differs from the file.
func (e *SettingsEditor) changed(tab int, path []string) bool {
	a, _ := config.Lookup(e.objs[tab], path)
	b, _ := config.Lookup(e.orig[tab], path)
	return !jsonEqual(a, b)
}

// dirty reports whether tab has any pending edit.
func (e *SettingsEditor) dirty(tab int) bool {
	a, _ := json.Marshal(e.pending(tab))
	b, _ := json.Marshal(e.orig[tab])
	return !jsonEqual(a, b)
}

// jsonEqual reports whether a and b hold the same JSON value, whatever the
// spacing and key order. A missing value equals only another missing value.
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
