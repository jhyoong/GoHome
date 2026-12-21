package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// openModel selects the model row name on the main screen and presses Enter.
func openModel(t *testing.T, e *SettingsEditor, name string) {
	t.Helper()
	e.cursor = e.firstRow()
	for range len(e.rows()) {
		if r := e.current(); r.kind == rowModel && r.text == name {
			e.HandleInput(seKey(tea.KeyEnter))
			if e.screen != screenModel || e.model != name {
				t.Fatalf("model screen for %q not open", name)
			}
			return
		}
		e.HandleInput(seKey(tea.KeyDown))
	}
	t.Fatalf("no model row %q", name)
}

// fieldLabels returns the labels of the field rows the editor shows.
func fieldLabels(e *SettingsEditor) []string {
	var labels []string
	for _, r := range e.rows() {
		if r.kind == rowField {
			labels = append(labels, r.field.Label)
		}
	}
	return labels
}

func seRune(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

const modelA = `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "baseURL": "http://h", "modelName": "m", "contextWindow": 200000}}}`

func TestModelScreenWireFields(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	openModel(t, e, "a")
	labels := fieldLabels(e)
	for _, want := range []string{"wire", "baseURL", "maxTokensField", "chatTemplateEnableThinking"} {
		if !slices.Contains(labels, want) {
			t.Errorf("no %s row in %v", want, labels)
		}
	}
	for _, not := range []string{"thinkingBudget", "promptCache"} {
		if slices.Contains(labels, not) {
			t.Errorf("%s row shown on openai", not)
		}
	}
	lines := editorLines(e, 100)
	if !strings.HasPrefix(lines[0], "Configuration › Global › Models › a") {
		t.Errorf("header = %q", lines[0])
	}
	out := strings.Join(lines, "\n")
	for _, g := range []string{"CONNECTION", "OUTPUT", "THINKING", "ADVANCED"} {
		if !strings.Contains(out, "  "+g) {
			t.Errorf("no %s heading", g)
		}
	}
	if foot := footerLines(lines)[0]; foot != "↑↓ move │ Enter edit │ Del unset │ n rename │ x delete config │ Esc back" {
		t.Errorf("footer = %q", foot)
	}
	e.HandleInput(seKey(tea.KeyEsc))
	if e.screen != screenMain || e.current().text != "a" {
		t.Errorf("Esc: screen %d, row %q", e.screen, e.current().text)
	}
}

func TestModelScreenFieldEdit(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	openModel(t, e, "a")
	selectField(t, e, "contextWindow")
	e.HandleInput(seKey(tea.KeyEnter))
	backspaces(e, 6)
	seType(e, "64000")
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a", "contextWindow"}); string(v) != "64000" {
		t.Errorf("contextWindow = %s", v)
	}
	if row := editorRow(t, e, "contextWindow"); !strings.Contains(row, "⚠ below 128k") {
		t.Errorf("row = %q", row)
	}
}

func TestAddModelRequired(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	for e.current().kind != rowAddModel {
		e.HandleInput(seKey(tea.KeyDown))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	for _, bad := range []string{"a", "x.y", ""} {
		seType(e, bad)
		e.HandleInput(seKey(tea.KeyEnter))
		if e.screen != screenMain || e.naming == nil || e.naming.err == "" {
			t.Fatalf("name %q accepted", bad)
		}
		backspaces(e, len(bad))
	}
	seType(e, "new")
	e.HandleInput(seKey(tea.KeyEnter))
	if e.screen != screenModel || e.model != "new" {
		t.Fatalf("model screen for new not open")
	}
	if v, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "new"}); !ok || string(v) != "{}" {
		t.Errorf("entry = %s", v)
	}
	for _, label := range []string{"wire", "baseURL", "modelName", "contextWindow"} {
		if row := editorRow(t, e, label); !strings.Contains(row, "required") {
			t.Errorf("%s row = %q", label, row)
		}
	}
	if row := editorRow(t, e, "maxTokens"); strings.Contains(row, "required") {
		t.Errorf("maxTokens row = %q", row)
	}
	e.HandleInput(seKey(tea.KeyEsc))
	if row := editorRow(t, e, "new"); !strings.Contains(row, "incomplete") {
		t.Errorf("main row = %q", row)
	}
	if row := editorRow(t, e, "a"); strings.Contains(row, "incomplete") {
		t.Errorf("a row = %q", row)
	}
}

func TestRenameUpdatesRefs(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"defaultModel": "a", "autoMode": {"model": "a"},
		"modelConfig": {"a": {"wire": "openai", "modelName": "m"}}}`, `{}`)
	openModel(t, e, "a")
	e.HandleInput(seRune('n'))
	backspaces(e, 1)
	seType(e, "b")
	e.HandleInput(seKey(tea.KeyEnter))
	obj := e.objs[tabGlobal]
	if _, ok := config.Lookup(obj, []string{"modelConfig", "a"}); ok {
		t.Error("modelConfig.a still there")
	}
	if v, _ := config.Lookup(obj, []string{"modelConfig", "b", "modelName"}); string(v) != `"m"` {
		t.Errorf("modelConfig.b.modelName = %s", v)
	}
	for _, p := range [][]string{{"defaultModel"}, {"autoMode", "model"}} {
		if v, _ := config.Lookup(obj, p); string(v) != `"b"` {
			t.Errorf("%v = %s", p, v)
		}
	}
	if e.screen != screenModel || e.model != "b" {
		t.Errorf("screen %d, model %q", e.screen, e.model)
	}
}

func TestRenameNotOfferedForUntouched(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	e.HandleInput(seKey(tea.KeyTab))
	openModel(t, e, "a")
	e.HandleInput(seRune('n'))
	if e.naming != nil {
		t.Error("rename started for a model this file does not set")
	}
}

func TestDeleteProjectOverride(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{"modelConfig":{"a":{"maxTokens":1}}}`)
	e.HandleInput(seKey(tea.KeyTab))
	openModel(t, e, "a")
	e.HandleInput(seRune('x'))
	if out := strings.Join(editorLines(e, 100), "\n"); !strings.Contains(out, "Delete a from this file? y/n") {
		t.Errorf("no confirmation:\n%s", out)
	}
	e.HandleInput(seRune('y'))
	if _, ok := config.Lookup(e.objs[tabProject], []string{"modelConfig", "a"}); ok {
		t.Error("project modelConfig.a still there")
	}
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a", "modelName"}); !ok {
		t.Error("global modelConfig.a changed")
	}
	if e.screen != screenMain {
		t.Errorf("screen = %d", e.screen)
	}
}

func TestDeleteGlobalCancel(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	openModel(t, e, "a")
	e.HandleInput(seRune('x'))
	e.HandleInput(seRune('n'))
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a"}); !ok {
		t.Error("n deleted the entry")
	}
	e.HandleInput(seRune('x'))
	e.HandleInput(seRune('y'))
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a"}); ok {
		t.Error("y kept the entry")
	}
}

func TestDeleteNotOfferedForUntouched(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	e.HandleInput(seKey(tea.KeyTab))
	openModel(t, e, "a")
	if foot := strings.Join(footerLines(editorLines(e, 100)), "\n"); strings.Contains(foot, "x delete config") || strings.Contains(foot, "n rename") {
		t.Errorf("footer = %q", foot)
	}
	e.HandleInput(seRune('x'))
	if e.confirm {
		t.Error("x asked to delete")
	}
	if out := strings.Join(editorLines(e, 100), "\n"); strings.Contains(out, "Delete a") {
		t.Errorf("confirmation shown:\n%s", out)
	}
}

func TestDelOnModelRowDoesNothing(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	for e.current().kind != rowModel {
		e.HandleInput(seKey(tea.KeyDown))
	}
	e.HandleInput(seKey(tea.KeyDelete))
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a"}); !ok {
		t.Error("Del removed the model")
	}
}

func TestWireChangeRemovesKeys(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig": {"a": {"wire": "openai", "modelName": "m", "chatTemplateEnableThinking": true}}}`, `{}`)
	openModel(t, e, "a")
	selectField(t, e, "wire")
	e.HandleInput(seKey(tea.KeyEnter))
	for e.edit.buf != "anthropic" {
		e.HandleInput(seKey(tea.KeyRight))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"modelConfig", "a", "chatTemplateEnableThinking"}); ok {
		t.Error("chatTemplateEnableThinking kept")
	}
	if !slices.Contains(e.removed[tabGlobal], "modelConfig.a.chatTemplateEnableThinking") {
		t.Errorf("removed = %v", e.removed)
	}
	if labels := fieldLabels(e); !slices.Contains(labels, "promptCache") || slices.Contains(labels, "chatTemplateEnableThinking") {
		t.Errorf("rows = %v", labels)
	}
}

func TestModelScreenSecretMasked(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig": {"a": {"wire": "anthropic", "modelName": "m", "apiKey": "sk-secret"}}}`, `{}`)
	openModel(t, e, "a")
	if row := editorRow(t, e, "apiKey"); !strings.Contains(row, "••••••") {
		t.Errorf("row = %q", row)
	}
	selectField(t, e, "apiKey")
	e.HandleInput(seKey(tea.KeyEnter))
	if e.edit == nil || e.edit.buf != "" {
		t.Fatalf("edit = %+v", e.edit)
	}
	for _, l := range editorLines(e, 100) {
		if strings.Contains(l, "sk-secret") {
			t.Fatalf("secret shown: %q", l)
		}
	}
}

func TestPasteStripsLineBreaks(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	openModel(t, e, "a")
	selectField(t, e, "baseURL")
	e.HandleInput(seKey(tea.KeyEnter))
	backspaces(e, len("http://h"))
	e.HandlePaste("  https://x.example/v1\r\n")
	if e.edit.buf != "https://x.example/v1" {
		t.Errorf("buf = %q", e.edit.buf)
	}
	e.HandlePaste("a\nb")
	if e.edit.buf != "https://x.example/v1ab" {
		t.Errorf("buf = %q", e.edit.buf)
	}
}
