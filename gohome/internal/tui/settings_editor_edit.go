package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

type fieldEdit struct {
	lineInput
	field  config.Field
	err    string
	start  string
	opened string
	stored json.RawMessage
}

func (ed *fieldEdit) typed() bool {
	switch ed.field.Kind {
	case config.FieldInt, config.FieldFloat, config.FieldText, config.FieldSecret, config.FieldColor:
		return true
	}
	return false
}

func (ed *fieldEdit) changed() bool { return ed.buf != ed.start }

func (ed *fieldEdit) text() string {
	if ed.changed() {
		return ed.buf
	}
	return ed.opened
}

func (ed *fieldEdit) cycles() bool {
	switch ed.field.Kind {
	case config.FieldChoice, config.FieldModelRef, config.FieldColor:
		return true
	}
	return false
}

func (e *SettingsEditor) pending(tab int) map[string]json.RawMessage {
	return e.objs[tab]
}

func (e *SettingsEditor) handleEdit(msg tea.KeyPressMsg) {
	ed := e.edit
	switch msg.String() {
	case "esc":
		e.edit = nil
	case "enter":
		v, err := e.checkInput(ed.field, ed.text())
		if err != nil {
			ed.err = err.Error()
			return
		}
		if !ed.changed() && ed.start != ed.opened {
			v = ed.stored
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
			ed.backspace()
			e.recheck()
		}
	default:
		e.addEditText(typedText(msg))
	}
}

func (e *SettingsEditor) addEditText(s string) {
	if e.edit == nil || !e.edit.typed() || s == "" {
		return
	}
	e.edit.add(s)
	e.recheck()
}

func (e *SettingsEditor) recheck() {
	e.edit.err = ""
	if _, err := e.checkInput(e.edit.field, e.edit.text()); err != nil {
		e.edit.err = err.Error()
	}
}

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
	text := e.startText(f)
	e.edit = &fieldEdit{field: f, opened: text, start: text, lineInput: lineInput{secret: f.Kind == config.FieldSecret}}
	if e.edit.typed() {
		e.edit.start = showLine(text)
	}
	e.edit.buf = e.edit.start
	e.edit.stored, _ = e.effective(f)
	if e.edit.buf != "" {
		e.recheck()
	}
}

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

func (e *SettingsEditor) effective(f config.Field) (json.RawMessage, bool) {
	if v, ok := config.Lookup(e.objs[e.tab], f.Path); ok {
		return v, true
	}
	if e.tab == tabProject {
		return config.Lookup(e.objs[tabGlobal], f.Path)
	}
	return nil, false
}

func (e *SettingsEditor) unset() {
	if r := e.current(); r.kind == rowField {
		config.DeleteValue(e.objs[e.tab], r.field.Path)
		e.afterChange(r.field)
	}
}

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

func (e *SettingsEditor) choices(f config.Field) []string {
	if f.Kind != config.FieldModelRef {
		return f.Choices
	}
	return e.modelNames()
}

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
