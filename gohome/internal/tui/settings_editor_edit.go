package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// fieldEdit is the state of a field being edited on the selected row.
type fieldEdit struct {
	field config.Field
	buf   string // typed text, or the selected choice
	err   string // the Parse or Check error of buf, or ""
}

// typed reports whether the field takes typed text.
func (ed *fieldEdit) typed() bool {
	switch ed.field.Kind {
	case config.FieldInt, config.FieldFloat, config.FieldText, config.FieldSecret, config.FieldColor:
		return true
	}
	return false
}

// cycles reports whether ←→ cycle the field's choices.
func (ed *fieldEdit) cycles() bool {
	switch ed.field.Kind {
	case config.FieldChoice, config.FieldModelRef, config.FieldColor:
		return true
	}
	return false
}

// pending returns the object of tab with the pending edits.
func (e *SettingsEditor) pending(tab int) map[string]json.RawMessage {
	return e.objs[tab]
}

// handleEdit handles a key in edit mode.
func (e *SettingsEditor) handleEdit(msg tea.KeyPressMsg) {
	ed := e.edit
	switch msg.String() {
	case "esc":
		e.edit = nil
	case "enter":
		v, err := e.checkInput(ed.field, ed.buf)
		if err != nil {
			ed.err = err.Error()
			return
		}
		config.SetValue(e.objs[e.tab], ed.field.Path, v)
		e.edit = nil
		e.afterChange(ed.field)
	case "left", "right":
		if ed.cycles() {
			ed.buf = cycle(e.choices(ed.field), ed.buf, msg.String() == "right")
			e.recheck()
		}
	case "backspace":
		if ed.typed() && ed.buf != "" {
			_, size := utf8.DecodeLastRuneInString(ed.buf)
			ed.buf = ed.buf[:len(ed.buf)-size]
			e.recheck()
		}
	default:
		e.addEditText(typedText(msg))
	}
}

// addEditText adds s to the input of a field that takes typed text.
func (e *SettingsEditor) addEditText(s string) {
	if e.edit == nil || !e.edit.typed() || s == "" {
		return
	}
	e.edit.buf += strings.ReplaceAll(s, "\x00", "")
	e.recheck()
}

// recheck runs the checks on the input after a change.
func (e *SettingsEditor) recheck() {
	e.edit.err = ""
	if _, err := e.checkInput(e.edit.field, e.edit.buf); err != nil {
		e.edit.err = err.Error()
	}
}

// startEdit edits the selected field: a toggle for on/off, else edit mode.
// External fields are edited in $EDITOR.
func (e *SettingsEditor) startEdit() {
	r := e.current()
	if r.kind != rowField {
		return
	}
	f := r.field
	switch f.Kind {
	case config.FieldExternal:
		return
	case config.FieldBool:
		on := f.Default == "on"
		if v, ok := e.effective(f); ok {
			_ = json.Unmarshal(v, &on)
		}
		v := json.RawMessage("true")
		if on {
			v = json.RawMessage("false")
		}
		config.SetValue(e.objs[e.tab], f.Path, v)
		return
	}
	e.edit = &fieldEdit{field: f, buf: e.startText(f)}
	if e.edit.buf != "" {
		e.recheck()
	}
}

// startText returns the text the input starts with: the value this file or
// the global file sets, else the default when it is a value. A secret
// starts empty.
func (e *SettingsEditor) startText(f config.Field) string {
	if f.Kind == config.FieldSecret {
		return ""
	}
	if v, ok := e.effective(f); ok {
		return f.Format(v)
	}
	switch f.Kind {
	case config.FieldInt, config.FieldFloat, config.FieldChoice, config.FieldColor:
		if _, err := f.Parse(f.Default); err == nil {
			return f.Default
		}
	}
	return ""
}

// effective returns the value of f that the current tab uses from a file:
// its own, or on Project the global one.
func (e *SettingsEditor) effective(f config.Field) (json.RawMessage, bool) {
	if v, ok := config.Lookup(e.objs[e.tab], f.Path); ok {
		return v, true
	}
	if e.tab == tabProject {
		return config.Lookup(e.objs[tabGlobal], f.Path)
	}
	return nil, false
}

// unset removes the selected field from the current file.
func (e *SettingsEditor) unset() {
	if r := e.current(); r.kind == rowField {
		config.DeleteValue(e.objs[e.tab], r.field.Path)
		e.afterChange(r.field)
	}
}

// checkInput parses input for f and checks it against both files with the
// value applied.
func (e *SettingsEditor) checkInput(f config.Field, input string) (json.RawMessage, error) {
	switch f.Kind {
	case config.FieldSecret, config.FieldColor, config.FieldModelRef:
		if strings.TrimSpace(input) == "" {
			return nil, errors.New("must not be empty")
		}
	}
	v, err := f.Parse(input)
	if err != nil {
		return nil, err
	}
	if f.Kind == config.FieldColor {
		if _, err := style.ParseColor(input); err != nil {
			return nil, err
		}
	}
	if f.Check == nil {
		return v, nil
	}
	objs := [2]map[string]json.RawMessage{config.CloneObject(e.objs[tabGlobal]), config.CloneObject(e.objs[tabProject])}
	if objs[e.tab] == nil {
		objs[e.tab] = map[string]json.RawMessage{}
	}
	config.SetValue(objs[e.tab], f.Path, v)
	s, err := config.Decode(objs[tabGlobal], objs[tabProject])
	if err != nil {
		return nil, err
	}
	if err := f.Check(v, s, e.model); err != nil {
		return nil, err
	}
	return v, nil
}

// choices returns what ←→ cycle for f: the merged model names for a model
// reference, else f.Choices.
func (e *SettingsEditor) choices(f config.Field) []string {
	if f.Kind != config.FieldModelRef {
		return f.Choices
	}
	var names []string
	for name := range e.merged().ModelConfig {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// cycle returns the choice after cur, or before it when next is false,
// wrapping at the ends. A cur not in choices starts at the first or last.
func cycle(choices []string, cur string, next bool) string {
	n := len(choices)
	if n == 0 {
		return cur
	}
	i := slices.Index(choices, cur)
	switch {
	case i < 0 && next:
		i = 0
	case i < 0:
		i = n - 1
	case next:
		i = (i + 1) % n
	default:
		i = (i + n - 1) % n
	}
	return choices[i]
}

// fieldWarn returns the warning for the value of f the current tab uses,
// or "".
func (e *SettingsEditor) fieldWarn(f config.Field, merged config.Settings) string {
	if f.Warn == nil {
		return ""
	}
	v, ok := e.effective(f)
	if !ok {
		return ""
	}
	return f.Warn(v, merged, e.model, e.opts.Env)
}
