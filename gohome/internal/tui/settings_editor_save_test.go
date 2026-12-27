package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type saveFixture struct {
	e                       *SettingsEditor
	globalPath, projectPath string
	saved, closed           int
	external                []string
}

func newSaveFixture(t *testing.T, global, project string) *saveFixture {
	t.Helper()
	dir := t.TempDir()
	f := &saveFixture{
		globalPath:  filepath.Join(dir, "home", ".gohome", "settings.json"),
		projectPath: filepath.Join(dir, "work", ".gohome", "settings.json"),
	}
	for _, w := range []struct{ path, data string }{{f.globalPath, global}, {f.projectPath, project}} {
		if w.data == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.path, []byte(w.data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.e = NewSettingsEditor(f.files(t), SettingsEditorOptions{
		OnClose: func() { f.closed++ },
		OnSaved: func() tea.Cmd { f.saved++; return nil },
		OnExternal: func(path string) tea.Cmd {
			f.external = append(f.external, path)
			return nil
		},
	})
	return f
}

func (f *saveFixture) files(t *testing.T) ConfigFiles {
	t.Helper()
	files := ReadConfigFiles(f.globalPath, f.projectPath)
	if err := errors.Join(files.GlobalErr, files.ProjectErr); err != nil {
		t.Fatal(err)
	}
	return files
}

var ctrlS = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
var ctrlE = tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}

func setField(t *testing.T, e *SettingsEditor, label, value string) {
	t.Helper()
	selectField(t, e, label)
	e.HandleInput(seKey(tea.KeyEnter))
	backspaces(e, len(e.edit.buf))
	seType(e, value)
	e.HandleInput(seKey(tea.KeyEnter))
	if e.edit != nil {
		t.Fatalf("%s = %q refused: %s", label, value, e.edit.err)
	}
}

func fileValue(t *testing.T, path string, key ...string) string {
	t.Helper()
	obj, err := config.ReadObject(path)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := config.Lookup(obj, key)
	return string(v)
}

func TestSaveWritesBothFiles(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(seKey(tea.KeyTab))
	setField(t, f.e, "shellTimeoutMs", "60000")
	f.e.HandleInput(ctrlS)
	if f.e.screen != screenSave {
		t.Fatal("save screen not open")
	}
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("global contextWarnPct = %q", got)
	}
	if got := fileValue(t, f.projectPath, "shellTimeoutMs"); got != "60000" {
		t.Errorf("project shellTimeoutMs = %q", got)
	}
	if f.saved != 1 || f.closed != 1 {
		t.Errorf("saved %d, closed %d", f.saved, f.closed)
	}
	if f.e.dirty(tabGlobal) || f.e.dirty(tabProject) {
		t.Error("still dirty after save")
	}
}

func TestSaveRefusesInvalid(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	before, _ := os.ReadFile(f.globalPath)
	e := f.e
	for e.current().kind != rowAddModel {
		e.HandleInput(seKey(tea.KeyDown))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	seType(e, "n")
	e.HandleInput(seKey(tea.KeyEnter))
	selectField(t, e, "wire")
	e.HandleInput(seKey(tea.KeyEnter))
	for e.edit.buf != "openai" {
		e.HandleInput(seKey(tea.KeyRight))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEsc))
	e.HandleInput(ctrlS)
	e.HandleInput(seKey(tea.KeyEnter))
	text := strings.Join(editorLines(e, 200), "\n")
	if e.screen != screenSave || !strings.Contains(text, "✗") || !strings.Contains(text, "contextWindow is required") {
		t.Errorf("screen %d:\n%s", e.screen, text)
	}
	after, _ := os.ReadFile(f.globalPath)
	if !bytes.Equal(before, after) {
		t.Error("global file changed")
	}
	if _, err := os.Stat(f.projectPath); err != nil {
		t.Fatal(err)
	}
	if f.saved != 0 || f.closed != 0 {
		t.Errorf("saved %d, closed %d", f.saved, f.closed)
	}
}

func TestSaveKeepsUnknownKeys(t *testing.T) {
	f := newSaveFixture(t, `{"futureKey":{"a":1},"shellTimeoutMs":60000,"modelConfig":{"a":{"wire":"openai","baseURL":"http://h","modelName":"m","contextWindow":200000}},"defaultModel":"a"}`, "")
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "futureKey"); !jsonEqual([]byte(got), []byte(`{"a":1}`)) {
		t.Errorf("futureKey = %s", got)
	}
	if got := fileValue(t, f.globalPath, "shellTimeoutMs"); got != "60000" {
		t.Errorf("shellTimeoutMs = %s", got)
	}
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("contextWarnPct = %s", got)
	}
}

func TestSaveCreatesProjectFile(t *testing.T) {
	f := newSaveFixture(t, modelA, "")
	if _, err := os.Stat(filepath.Dir(f.projectPath)); !os.IsNotExist(err) {
		t.Fatalf(".gohome exists: %v", err)
	}
	f.e.HandleInput(seKey(tea.KeyTab))
	setField(t, f.e, "shellTimeoutMs", "60000")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.projectPath, "shellTimeoutMs"); got != "60000" {
		t.Errorf("project shellTimeoutMs = %q", got)
	}
	if f.saved != 1 {
		t.Errorf("saved %d", f.saved)
	}
}

func TestSaveCreatesGlobalFile(t *testing.T) {
	f := newSaveFixture(t, "", "")
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("global contextWarnPct = %q", got)
	}
	if _, err := os.Stat(f.projectPath); !os.IsNotExist(err) {
		t.Errorf("project file written: %v", err)
	}
}

func TestSaveDialogSplit(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "shellTimeoutMs", "60000")
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	text := strings.Join(editorLines(f.e, 400), "\n")
	for _, want := range []string{f.globalPath, "Applies now: contextWarnPct", "After restart: shellTimeoutMs", "(unset) → 60000", "Save", "Discard changes", "Keep editing"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, f.projectPath) {
		t.Errorf("unchanged project file listed:\n%s", text)
	}
}

func TestSaveDialogMasksSecret(t *testing.T) {
	f := newSaveFixture(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","baseURL":"http://h","modelName":"m","contextWindow":200000,"apiKey":"sk-old"}}}`, `{}`)
	openModel(t, f.e, "a")
	setField(t, f.e, "apiKey", "sk-new-secret")
	f.e.HandleInput(seKey(tea.KeyEsc))
	f.e.HandleInput(ctrlS)
	text := strings.Join(editorLines(f.e, 100), "\n")
	if strings.Contains(text, "sk-new") || strings.Contains(text, "sk-old") {
		t.Errorf("secret shown:\n%s", text)
	}
	if !strings.Contains(text, "modelConfig.a.apiKey") || !strings.Contains(text, "•") {
		t.Errorf("no masked apiKey line:\n%s", text)
	}
}

func TestSaveDialogRemovedKeys(t *testing.T) {
	f := newSaveFixture(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","baseURL":"http://h","modelName":"m","contextWindow":200000,"chatTemplateEnableThinking":true}}}`, `{}`)
	e := f.e
	openModel(t, e, "a")
	selectField(t, e, "wire")
	e.HandleInput(seKey(tea.KeyEnter))
	for e.edit.buf != "anthropic" {
		e.HandleInput(seKey(tea.KeyRight))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEsc))
	e.HandleInput(ctrlS)
	text := strings.Join(editorLines(e, 100), "\n")
	if !strings.Contains(text, "modelConfig.a.chatTemplateEnableThinking  on → (removed)") {
		t.Errorf("no removed line:\n%s", text)
	}
	e.HandleInput(seKey(tea.KeyEsc))
	openModel(t, e, "a")
	e.HandleInput(seRune('n'))
	backspaces(e, 1)
	seType(e, "b")
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEsc))
	e.HandleInput(ctrlS)
	if text := strings.Join(editorLines(e, 100), "\n"); strings.Contains(text, "(removed)") {
		t.Errorf("stale removed line:\n%s", text)
	}
}

func TestSaveDiscardAndKeepEditing(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	before, _ := os.ReadFile(f.globalPath)
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(seKey(tea.KeyEsc))
	if f.e.screen != screenSave {
		t.Fatal("save screen not open")
	}
	f.e.HandleInput(seKey(tea.KeyRight))
	f.e.HandleInput(seKey(tea.KeyRight))
	f.e.HandleInput(seKey(tea.KeyEnter))
	if f.e.screen != screenMain || f.closed != 0 || !f.e.dirty(tabGlobal) {
		t.Fatalf("keep editing: screen %d, closed %d", f.e.screen, f.closed)
	}
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyRight))
	f.e.HandleInput(seKey(tea.KeyEnter))
	if f.closed != 1 || f.saved != 0 || f.e.dirty(tabGlobal) {
		t.Errorf("discard: closed %d, saved %d, dirty %v", f.closed, f.saved, f.e.dirty(tabGlobal))
	}
	after, _ := os.ReadFile(f.globalPath)
	if !bytes.Equal(before, after) {
		t.Error("global file changed")
	}
}

func TestExternalRowOpensEditor(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	selectField(t, f.e, "systemPrompt")
	f.e.HandleInput(seKey(tea.KeyEnter))
	f.e.HandleInput(seKey(tea.KeyTab))
	f.e.HandleInput(ctrlE)
	if len(f.external) != 2 || f.external[0] != f.globalPath || f.external[1] != f.projectPath {
		t.Errorf("external = %v", f.external)
	}
}

func TestExternalAsksToDiscard(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	selectField(t, f.e, "systemPrompt")
	f.e.HandleInput(seKey(tea.KeyEnter))
	text := strings.Join(editorLines(f.e, 100), "\n")
	if len(f.external) != 0 || !strings.Contains(text, "Discard unsaved changes and open $EDITOR? y/n") {
		t.Fatalf("external %v:\n%s", f.external, text)
	}
	f.e.HandleInput(seRune('n'))
	if len(f.external) != 0 || !f.e.dirty(tabGlobal) {
		t.Fatal("n did not cancel")
	}
	f.e.HandleInput(ctrlE)
	f.e.HandleInput(seRune('y'))
	if len(f.external) != 1 || f.e.dirty(tabGlobal) {
		t.Errorf("external %v, dirty %v", f.external, f.e.dirty(tabGlobal))
	}
}

func TestExternalOnFileError(t *testing.T) {
	e := NewSettingsEditor(ConfigFiles{
		GlobalPath: "/g", ProjectPath: "/p",
		Global: map[string]json.RawMessage{}, ProjectErr: os.ErrInvalid,
	}, SettingsEditorOptions{OnExternal: func(path string) tea.Cmd {
		if path != "/p" {
			t.Errorf("path = %q", path)
		}
		return func() tea.Msg { return nil }
	}})
	e.HandleInput(seKey(tea.KeyTab))
	if cmd := e.HandleInput(ctrlE); cmd == nil {
		t.Error("no command")
	}
}

func TestMergedRequiredAndNames(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig": {"p": {"wire": "openai"}}}`,
		`{"modelConfig": {"p": {"baseURL": "http://h", "modelName": "m", "contextWindow": 200000}, "q": {"wire": "openai"}}}`)
	for tab, want := range []bool{true, false} {
		if row := editorRow(t, e, "p"); strings.Contains(row, "incomplete") != want {
			t.Errorf("tab %d p row = %q", tab, row)
		}
		openModel(t, e, "p")
		for _, label := range []string{"baseURL", "modelName", "contextWindow"} {
			if row := editorRow(t, e, label); strings.Contains(row, "required") != want {
				t.Errorf("tab %d %s row = %q", tab, label, row)
			}
		}
		e.HandleInput(seKey(tea.KeyEsc))
		e.switchTab()
	}
	if e.tab != tabGlobal {
		t.Fatal("want the Global tab")
	}
	for e.current().kind != rowAddModel {
		e.HandleInput(seKey(tea.KeyDown))
	}
	e.HandleInput(seKey(tea.KeyEnter))
	seType(e, "q")
	e.HandleInput(seKey(tea.KeyEnter))
	if e.naming == nil || e.naming.err == "" {
		t.Error("name q, set in the project file, accepted on Global")
	}
}

func TestSaveProjectFailsAfterGlobal(t *testing.T) {
	f := newSaveFixture(t, modelA, ``)
	blocker := filepath.Join(filepath.Dir(f.globalPath), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.e.paths[tabProject] = filepath.Join(blocker, "settings.json")
	f.e.errs[tabProject] = errors.New("not a folder")
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(seKey(tea.KeyTab))
	setField(t, f.e, "shellTimeoutMs", "60000")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("global contextWarnPct = %q", got)
	}
	if f.saved != 1 || f.closed != 0 {
		t.Errorf("saved %d, closed %d", f.saved, f.closed)
	}
	if f.e.screen != screenSave || f.e.saveErr == "" {
		t.Errorf("screen %d, saveErr %q", f.e.screen, f.e.saveErr)
	}
	if f.e.dirty(tabGlobal) || !f.e.dirty(tabProject) {
		t.Error("want only the project tab dirty")
	}
}

func TestWizardAsksToDiscard(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	wizards := 0
	f.e.opts.OnWizard = func() { wizards++ }
	setField(t, f.e, "contextWarnPct", "0.5")
	rows := f.e.rows()
	f.e.cursor = len(rows) - 1
	if rows[f.e.cursor].kind != rowWizard {
		t.Fatalf("last row = %+v", rows[f.e.cursor])
	}
	f.e.HandleInput(seKey(tea.KeyEnter))
	text := strings.Join(editorLines(f.e, 100), "\n")
	if wizards != 0 || !strings.Contains(text, "Discard unsaved changes and run the setup wizard? y/n") {
		t.Fatalf("wizards %d:\n%s", wizards, text)
	}
	f.e.HandleInput(seRune('n'))
	if wizards != 0 || !f.e.dirty(tabGlobal) {
		t.Fatal("n did not cancel")
	}
	f.e.HandleInput(seKey(tea.KeyEnter))
	f.e.HandleInput(seRune('y'))
	if wizards != 1 || f.e.dirty(tabGlobal) {
		t.Errorf("wizards %d, dirty %v", wizards, f.e.dirty(tabGlobal))
	}
}

func TestSaveGlobalWithSkippedProject(t *testing.T) {
	f := newSaveFixture(t, modelA, `{"defaultModel": "missing"}`)
	f.e.skipped = errors.New("project skipped")
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if f.e.saveErr != "" || f.saved != 1 {
		t.Fatalf("saveErr %q, saved %d", f.e.saveErr, f.saved)
	}
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("global contextWarnPct = %q", got)
	}
	f.e.HandleInput(seKey(tea.KeyTab))
	setField(t, f.e, "shellTimeoutMs", "60000")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if !strings.HasPrefix(f.e.saveErr, "the project settings: ") {
		t.Errorf("saveErr = %q", f.e.saveErr)
	}
}

func TestSaveErrorWraps(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	e.openSave()
	e.saveErr = strings.Repeat("word ", 30) + "END"
	if text := strings.Join(editorLines(e, 60), "\n"); !strings.Contains(text, "END") {
		t.Errorf("error cut:\n%s", text)
	}
}

func TestSaveDialogBrokenOtherFile(t *testing.T) {
	e := NewSettingsEditor(ConfigFiles{
		GlobalPath: "/g", ProjectPath: "/p",
		GlobalErr: errors.New("bad"), Project: map[string]json.RawMessage{},
	}, SettingsEditorOptions{})
	e.SetMaxH(20)
	e.HandleInput(seKey(tea.KeyTab))
	setField(t, e, "shellTimeoutMs", "60000")
	e.HandleInput(seKey(tea.KeyTab))
	e.HandleInput(seKey(tea.KeyEsc))
	if e.screen != screenSave {
		t.Fatalf("screen = %d", e.screen)
	}
	if text := strings.Join(editorLines(e, 100), "\n"); !strings.Contains(text, "Keep editing") {
		t.Errorf("no buttons:\n%s", text)
	}
}

func TestSaveDialogLongerThanList(t *testing.T) {
	var models []string
	for i := range 6 {
		models = append(models, fmt.Sprintf(`"m%d":{"wire":"openai","baseURL":"http://h","modelName":"n","contextWindow":1000,"maxTokens":10,"apiKey":"k"}`, i))
	}
	e, _ := newTestSettingsEditor(t, `{"modelConfig":{`+strings.Join(models, ",")+`}}`, `{}`)
	e.SetMaxH(20)
	for i := range 6 {
		openModel(t, e, fmt.Sprintf("m%d", i))
		e.HandleInput(seRune('x'))
		e.HandleInput(seRune('y'))
	}
	e.HandleInput(ctrlS)
	if e.screen != screenSave {
		t.Fatalf("screen = %d", e.screen)
	}
	lines := editorLines(e, 100)
	if len(lines) > 20 {
		t.Errorf("%d lines for maxH 20", len(lines))
	}
}

func TestDiscardFromTheLastRow(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *Model, *SettingsEditor){
		"renamed model": func(t *testing.T, m *Model, e *SettingsEditor) {
			openModel(t, e, "a")
			m.Update(seRune('n'))
			typeRunes(m, "b")
			m.Update(seKey(tea.KeyEnter))
		},
		"two added models": func(t *testing.T, m *Model, e *SettingsEditor) {
			for _, model := range []string{"x", "y"} {
				for e.current().kind != rowAddModel {
					m.Update(seKey(tea.KeyDown))
				}
				m.Update(seKey(tea.KeyEnter))
				typeRunes(m, model)
				m.Update(seKey(tea.KeyEnter))
				m.Update(seKey(tea.KeyEsc))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(80, 24)
			f := newSaveFixture(t, modelA, `{}`)
			m.SetSlashCallbacks(SlashCallbacks{OpenConfig: func() (ConfigFiles, error) { return f.files(t), nil }})
			m.handleSlashCommand("/config")
			e := m.activeModal.(*SettingsEditor)
			change(t, m, e)
			for range 60 {
				m.Update(seKey(tea.KeyDown))
			}

			m.Update(ctrlE)
			m.Update(seRune('y'))

			if e.screen == screenModel || e.cursor >= len(e.rows()) {
				t.Fatalf("screen %v, cursor %d of %d rows; want a row of the main screen", e.screen, e.cursor, len(e.rows()))
			}
			m.View()
		})
	}
}
