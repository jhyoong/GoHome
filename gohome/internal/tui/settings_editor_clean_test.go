package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const hostileValue = "a\nb\r\tc\x1b[8md\x1b]0;t\x07e\u202ef\u200b"

func requireCleanLines(t *testing.T, where string, e *SettingsEditor) {
	t.Helper()
	for _, width := range []int{40, 100, 300} {
		for _, l := range e.Render(width) {
			if strings.ContainsAny(l, "\n\r\t\x07\u202e\u200b") || strings.Contains(l, "\x1b[8m") || strings.Contains(l, "\x1b]") {
				t.Errorf("%s, width %d: raw text in %q", where, width, l)
			}
		}
	}
}

func TestSettingsEditorCleansFileText(t *testing.T) {
	v, _ := json.Marshal(hostileValue)
	project := `{"defaultModel":` + string(v) + `,"theme":` + string(v) + `,"autoCompactPrompt":` + string(v) +
		`,"retry":{"max":` + string(v) + `},"modelConfig":{` + string(v) + `:{"wire":"openai"`
	for _, f := range config.ModelFields() {
		if len(f.Path) == 1 && f.Kind != config.FieldExternal && f.Path[0] != "wire" {
			project += `,"` + f.Path[0] + `":` + string(v)
		}
	}
	project += "}}}"
	files := ConfigFiles{GlobalPath: "/g/" + hostileValue, ProjectPath: "/p/" + hostileValue,
		Global: testObject(t, `{}`), Project: testObject(t, project), ProjectSkipped: errors.New(hostileValue)}
	e := NewSettingsEditor(files, SettingsEditorOptions{})
	e.switchTab()
	requireCleanLines(t, "main", e)
	if out := strings.Join(editorLines(e, 300), "\n"); !strings.Contains(out, `a\nb\x0d\tc\x1b[8md\x1b]0;t\x07e\u202ef\u200b`) {
		t.Errorf("the model name is not shown as text:\n%s", out)
	}

	i := slices.IndexFunc(e.rows(), func(r settingsRow) bool { return r.kind == rowModel })
	e.cursor = i
	e.HandleInput(seKey(tea.KeyEnter))
	if e.screen != screenModel || e.model != hostileValue {
		t.Fatalf("model screen not open: %q", e.model)
	}
	for i, r := range e.rows() {
		if r.kind != rowField {
			continue
		}
		e.cursor = i
		e.startEdit()
		requireCleanLines(t, "editing "+r.field.Label, e)
		e.edit = nil
	}
	e.HandleInput(tea.KeyPressMsg{Code: 'n', Text: "n"})
	requireCleanLines(t, "rename", e)
	e.HandleInput(seKey(tea.KeyEsc))
	e.HandleInput(tea.KeyPressMsg{Code: 'x', Text: "x"})
	requireCleanLines(t, "delete", e)
	e.HandleInput(tea.KeyPressMsg{Code: 'y', Text: "y"})
	e.openSave()
	e.saveErr = hostileValue
	requireCleanLines(t, "save", e)

	files.Project, files.ProjectErr = nil, errors.New(hostileValue)
	e = NewSettingsEditor(files, SettingsEditorOptions{})
	e.switchTab()
	requireCleanLines(t, "broken file", e)
}

func TestSettingsEditorCycleKeepsTheRealName(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig":{"a\u200b":{"wire":"openai"},"b":{"wire":"openai"}}}`, `{}`)
	selectField(t, e, "defaultModel")
	e.HandleInput(seKey(tea.KeyEnter))
	for e.edit.buf != "a\u200b" {
		e.HandleInput(seKey(tea.KeyRight))
	}
	requireCleanLines(t, "cycle", e)
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"defaultModel"}); !strings.Contains(string(v), "a\u200b") {
		t.Errorf("defaultModel = %s, want the name as it is in the file", v)
	}
}

func TestTextOverlayCleansText(t *testing.T) {
	o := NewTextOverlay("[identity: custom]\r\n"+hostileValue+"\nlast", func() {})
	o.SetMaxH(40)
	out := strings.Join(o.Render(80), "\n")
	if strings.ContainsAny(out, "\r\x1b\x07\u202e\u200b") {
		t.Errorf("raw text in %q", out)
	}
	if !strings.HasPrefix(out, "[identity: custom]\na\nb\\x0d") || !strings.Contains(out, `c\x1b[8md\x1b]0;t\x07e\u202ef\u200b`+"\nlast") {
		t.Errorf("want the text with codes:\n%s", out)
	}
}

func TestHelpTextIsNotChanged(t *testing.T) {
	if got, want := NewHelpOverlay(nil).text, strings.Join(helpLines, "\n"); got != want {
		t.Errorf("help text = %q, want %q", got, want)
	}
}

func TestStatusBarIsOneCleanLine(t *testing.T) {
	m := sizedModel(300, 24)
	m.SetActiveModel(hostileValue, "m"+hostileValue, 1000)
	m.SetCWD("/p/" + hostileValue)
	m.SetGitBranch("b\u202e")
	bar := m.statusBar()
	if strings.ContainsAny(bar, "\n\r\t\x07\u202e\u200b") || strings.Contains(bar, "\x1b[8m") {
		t.Errorf("raw text in the status bar: %q", bar)
	}
	if !strings.Contains(bar, `(ma\nb\x0d\tc\x1b[8md`) {
		t.Errorf("the model name is not shown as text: %q", bar)
	}
	m.handleSlashCommand("/tokens")
	if out := viewText(m); rowWith(out, "Token usage", `ma\nb\x0d\tc`) == "" {
		t.Errorf("tokens view:\n%s", out)
	}
}

func TestSettingsEditorOpenedValueKeepsItsText(t *testing.T) {
	const raw = "a\u200eb\nc\u200b"
	const project = `{"modelConfig":{"x":{"wire":"openai","modelName":"a\u200eb\nc\u200b"}}}`
	open := func() *SettingsEditor {
		e, _ := newTestSettingsEditor(t, project, `{}`)
		openModel(t, e, "x")
		selectField(t, e, "modelName")
		e.HandleInput(seKey(tea.KeyEnter))
		if row := editorRow(t, e, "modelName"); !strings.Contains(row, `a\u200eb\nc\u200b`) {
			t.Errorf("the field does not show the codes: %q", row)
		}
		return e
	}
	stored := func(e *SettingsEditor) (s string) {
		v, _ := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "x", "modelName"})
		_ = json.Unmarshal(v, &s)
		return s
	}
	e := open()
	e.HandleInput(seKey(tea.KeyEnter))
	if got := stored(e); got != raw || e.dirty(tabGlobal) {
		t.Errorf("stored %+q, dirty %v; want no change", got, e.dirty(tabGlobal))
	}
	e = open()
	seType(e, "Z")
	e.HandleInput(seKey(tea.KeyEnter))
	if got := stored(e); got != `a\u200eb\nc\u200bZ` {
		t.Errorf("stored %+q, want the text that was shown", got)
	}

	e, _ = newTestSettingsEditor(t, `{"modelConfig":{"a\u200e":{}}}`, `{}`)
	openModel(t, e, "a\u200e")
	e.HandleInput(tea.KeyPressMsg{Code: 'n', Text: "n"})
	e.HandleInput(seKey(tea.KeyEnter))
	if e.naming == nil || e.naming.err == "" || e.model != "a\u200e" {
		t.Errorf("Enter without an edit renamed the model to %+q", e.model)
	}
}

func TestStatusLineIsClean(t *testing.T) {
	m := sizedModel(200, 24)
	m.SetSlashCallbacks(SlashCallbacks{SetModel: func(string) (string, int, error) { return "m", 1000, nil }})
	m.setModel("a\nb\x1b[8mc\u202ed")
	if out := viewText(m); rowWith(out, `Model set to a\nb\x1b[8mc\u202ed`) == "" {
		t.Errorf("status line:\n%s", out)
	}
	assertNoRawControls(t, m.View().Content)
}

func TestModelSelectorIsClean(t *testing.T) {
	const name = "a\nb\x1b[8mc\u202ed"
	ms := NewModelSelector(map[string]config.ModelConfig{name: {ModelName: "m" + name}}, name)
	var got string
	ms.SetOnSelect(func(n string) { got = n })
	for _, l := range ms.Render(100) {
		if strings.ContainsAny(l, "\n\u202e") || strings.Contains(l, "\x1b[8m") {
			t.Errorf("raw text in %q", l)
		}
	}
	if out := strings.Join(ms.Render(100), "\n"); rowWith(out, `a\nb\x1b[8mc\u202ed`, `ma\nb\x1b[8mc\u202ed (current)`) == "" {
		t.Errorf("names are not shown as text:\n%s", out)
	}
	ms.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got != name {
		t.Errorf("selected %q, want the real name", got)
	}
}

func TestModelMarksCurrentNameWithControls(t *testing.T) {
	const name = "z\x1b[8mb"
	m := sizedModel(100, 24)
	m.settings.ModelConfig = map[string]config.ModelConfig{"a": {ModelName: "ma"}, name: {ModelName: "mz"}}
	m.SetActiveModel(name, "mz", 1000)
	if out := viewText(m); rowWith(out, `z\x1b[8mb (mz)`) == "" {
		t.Errorf("status bar:\n%s", out)
	}
	m.slashModel(nil)
	if out := viewText(m); rowWith(out, `z\x1b[8mb`, "mz (current)") == "" {
		t.Errorf("the active model is not marked:\n%s", out)
	}
	var got string
	m.SetSlashCallbacks(SlashCallbacks{SetModel: func(n string) (string, int, error) { got = n; return "m", 1000, nil }})
	m.activeModal.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got != name {
		t.Errorf("Enter picked %q, want the active model", got)
	}
}
