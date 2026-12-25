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
	o := NewTextOverlay("[identity: custom]\r\n"+hostileValue+"\nlast", 40, func() {})
	out := strings.Join(o.Render(80), "\n")
	if strings.ContainsAny(out, "\r\x1b\x07\u202e\u200b") {
		t.Errorf("raw text in %q", out)
	}
	if !strings.HasPrefix(out, "[identity: custom]\na\nb\\x0d") || !strings.Contains(out, `c\x1b[8md\x1b]0;t\x07e\u202ef\u200b`+"\nlast") {
		t.Errorf("want the text with codes:\n%s", out)
	}
}

func TestHelpTextIsNotChanged(t *testing.T) {
	if got, want := NewHelpOverlay(40, nil).text, strings.Join(helpLines, "\n"); got != want {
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
