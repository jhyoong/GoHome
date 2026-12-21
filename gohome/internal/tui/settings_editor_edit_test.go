package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// selectField moves the cursor to the field row with label.
func selectField(t *testing.T, e *SettingsEditor, label string) {
	t.Helper()
	e.cursor = e.firstRow()
	for range len(e.rows()) {
		if r := e.current(); r.kind == rowField && r.field.Label == label {
			return
		}
		e.HandleInput(seKey(tea.KeyDown))
	}
	t.Fatalf("no field %q", label)
}

// seType sends s to e one key at a time.
func seType(e *SettingsEditor, s string) {
	for _, r := range s {
		e.HandleInput(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func backspaces(e *SettingsEditor, n int) {
	for range n {
		e.HandleInput(seKey(tea.KeyBackspace))
	}
}

// inEditMode reports whether the footer shows the edit mode pairs.
func inEditMode(e *SettingsEditor) bool {
	foot := footerLines(editorLines(e, 100))
	return len(foot) > 0 && foot[0] == "Enter accept │ Esc cancel edit"
}

// lineAfter returns the rendered line after the row with label.
func lineAfter(t *testing.T, e *SettingsEditor, label string) string {
	t.Helper()
	lines := editorLines(e, 100)
	for i, l := range lines {
		f := strings.Fields(strings.TrimPrefix(l, " ▸"))
		if len(f) > 0 && f[0] == label && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	t.Fatalf("no row %q", label)
	return ""
}

func TestEditIntValidation(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"contextCritPct": 0.90}`, `{}`)
	selectField(t, e, "contextWarnPct")
	e.HandleInput(seKey(tea.KeyEnter))
	if !inEditMode(e) {
		t.Fatal("Enter did not open the input")
	}
	backspaces(e, 10)
	seType(e, "0.95")
	want := "✗ must be below contextCritPct (0.90)"
	if l := lineAfter(t, e, "contextWarnPct"); strings.TrimSpace(l) != want {
		t.Errorf("line under the row = %q, want %q", l, want)
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if !inEditMode(e) {
		t.Fatal("Enter accepted an invalid value")
	}
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"contextWarnPct"}); ok {
		t.Fatal("invalid value written")
	}
	backspaces(e, 2)
	seType(e, "75")
	if l := lineAfter(t, e, "contextWarnPct"); strings.Contains(l, "✗") {
		t.Errorf("error still shown: %q", l)
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if inEditMode(e) {
		t.Fatal("Enter did not accept a valid value")
	}
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"contextWarnPct"}); string(v) != "0.75" {
		t.Errorf("contextWarnPct = %s, want 0.75", v)
	}
	if row := editorRow(t, e, "contextWarnPct"); !strings.Contains(row, "0.75") || !strings.Contains(row, "●") {
		t.Errorf("row = %q", row)
	}
}

func TestEditGreyStartsWithInherited(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"shellTimeoutMs": 60000}`, `{}`)
	e.HandleInput(seKey(tea.KeyTab))
	selectField(t, e, "shellTimeoutMs")
	e.HandleInput(seKey(tea.KeyEnter))
	if row := editorRow(t, e, "shellTimeoutMs"); !strings.Contains(row, "60000") {
		t.Errorf("row = %q, want input 60000", row)
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabProject], []string{"shellTimeoutMs"}); string(v) != "60000" {
		t.Errorf("project shellTimeoutMs = %s, want 60000", v)
	}
}

func TestEditBoolToggle(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	selectField(t, e, "autoCompact")
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"autoCompact"}); string(v) != "false" {
		t.Errorf("autoCompact = %s, want false", v)
	}
	if inEditMode(e) {
		t.Error("a toggle opened edit mode")
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"autoCompact"}); string(v) != "true" {
		t.Errorf("autoCompact = %s, want true", v)
	}
}

func TestEditChoiceCycles(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	selectField(t, e, "autoCompactMode")
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyRight))
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"autoCompactMode"}); string(v) != `"leftover"` {
		t.Errorf("autoCompactMode = %s, want \"leftover\"", v)
	}
}

func TestEditModelRefCycles(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig": {"b": {"wire": "openai"}, "a": {"wire": "openai"}}}`, `{}`)
	selectField(t, e, "defaultModel")
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEnter))
	if !inEditMode(e) {
		t.Fatal("Enter accepted an empty model reference")
	}
	e.HandleInput(seKey(tea.KeyRight))
	e.HandleInput(seKey(tea.KeyRight))
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"defaultModel"}); string(v) != `"b"` {
		t.Errorf("defaultModel = %s, want \"b\"", v)
	}
}

// On Global, ←→ on a model reference cycles only the global file's models:
// the global file must load in every folder. Project cycles both files'.
func TestEditModelRefCyclesTabModels(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"modelConfig": {"a": {"wire": "openai"}}}`, `{"modelConfig": {"b": {"wire": "openai"}}}`)
	f := config.Field{Kind: config.FieldModelRef}
	if got := e.choices(f); len(got) != 1 || got[0] != "a" {
		t.Errorf("global choices = %v", got)
	}
	e.switchTab()
	if got := e.choices(f); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("project choices = %v", got)
	}
}

func TestEditColor(t *testing.T) {
	e := NewSettingsEditor(ConfigFiles{Global: testObject(t, `{}`), Project: testObject(t, `{}`)},
		SettingsEditorOptions{ThemeChoices: []string{"gray", "navy", "teal"}})
	selectField(t, e, "theme.selection")
	e.HandleInput(seKey(tea.KeyEnter))
	backspaces(e, 10)
	seType(e, "#12345z")
	if l := lineAfter(t, e, "theme.selection"); !strings.Contains(l, "✗") {
		t.Errorf("no error for a bad colour: %q", l)
	}
	backspaces(e, 1)
	seType(e, "6")
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"theme", "selection"}); string(v) != `"#123456"` {
		t.Errorf("theme.selection = %s", v)
	}
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyRight))
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"theme", "selection"}); string(v) != `"gray"` {
		t.Errorf("theme.selection after Right = %s, want \"gray\"", v)
	}
}

func TestDelUnsets(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"shellTimeoutMs": 60000}`, `{}`)
	selectField(t, e, "shellTimeoutMs")
	e.HandleInput(seKey(tea.KeyDelete))
	if _, ok := config.Lookup(e.objs[tabGlobal], []string{"shellTimeoutMs"}); ok {
		t.Error("Del kept the key")
	}
	if row := editorRow(t, e, "shellTimeoutMs"); !strings.Contains(row, "(default)") {
		t.Errorf("row = %q", row)
	}
}

func TestNotApplicable(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	row := editorRow(t, e, "autoCompactLeftover")
	if !strings.Contains(row, "—  only used in leftover mode") {
		t.Errorf("row = %q", row)
	}
	selectField(t, e, "autoCompactLeftover")
	e.HandleInput(seKey(tea.KeyEnter))
	if !inEditMode(e) {
		t.Error("a row that does not apply is not editable")
	}
}

func TestEscLayers(t *testing.T) {
	e, closed := newTestSettingsEditor(t, `{}`, `{}`)
	selectField(t, e, "shellTimeoutMs")
	e.HandleInput(seKey(tea.KeyEnter))
	seType(e, "5")
	e.HandleInput(seKey(tea.KeyEsc))
	if *closed || inEditMode(e) || e.dirty(tabGlobal) {
		t.Fatalf("Esc in edit mode: closed=%v edit=%v dirty=%v", *closed, inEditMode(e), e.dirty(tabGlobal))
	}
	e.HandleInput(seKey(tea.KeyEsc))
	if !*closed {
		t.Fatal("Esc with nothing pending did not close")
	}

	e, closed = newTestSettingsEditor(t, `{}`, `{}`)
	selectField(t, e, "autoCompact")
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEsc))
	if *closed {
		t.Error("Esc with a pending edit closed")
	}
	if e.screen != screenSave {
		t.Errorf("screen = %v, want the save screen", e.screen)
	}
}

func TestEditFooter(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	selectField(t, e, "shellTimeoutMs")
	e.HandleInput(seKey(tea.KeyEnter))
	if !inEditMode(e) {
		t.Errorf("footer = %q", footerLines(editorLines(e, 100)))
	}
}

func TestWarningShown(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"shellTimeoutMs": 60000}`, `{}`)
	e.fields[2].Warn = func(_ json.RawMessage, _ config.Settings, _ string, _ func(string) string) string { return "too low" }
	if !strings.HasSuffix(editorRow(t, e, "shellTimeoutMs"), "⚠ too low") {
		t.Errorf("row = %q", editorRow(t, e, "shellTimeoutMs"))
	}
}

func TestSecretNeverRendered(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "modelName": "m", "apiKey": "sk-secret"}}}`, `{}`)
	for _, tab := range []int{tabGlobal, tabProject} {
		e.tab = tab
		for _, w := range []int{40, 100, 200} {
			for _, l := range editorLines(e, w) {
				if strings.Contains(l, "sk-secret") {
					t.Fatalf("secret shown: %q", l)
				}
			}
		}
	}
}

func TestSecretInputMasked(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	f := config.Field{Path: []string{"secretX"}, Label: "secretX", Group: "GENERAL", Kind: config.FieldSecret}
	e.fields = append([]config.Field{f}, e.fields...)
	selectField(t, e, "secretX")
	e.HandleInput(seKey(tea.KeyEnter))
	if row := editorRow(t, e, "secretX"); !strings.Contains(row, "type to replace") {
		t.Errorf("row = %q", row)
	}
	seType(e, "sk-secret")
	for _, l := range editorLines(e, 100) {
		if strings.Contains(l, "sk-secret") {
			t.Fatalf("secret shown while typing: %q", l)
		}
	}
	e.HandleInput(seKey(tea.KeyEnter))
	if v, _ := config.Lookup(e.objs[tabGlobal], []string{"secretX"}); string(v) != `"sk-secret"` {
		t.Errorf("secretX = %s", v)
	}
}

func TestSettingsEditorSmallMaxH(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	for _, h := range []int{10, 6, 3, 1} {
		e.SetMaxH(h)
		if n := len(editorLines(e, 40)); n > h {
			t.Errorf("maxH %d: %d lines", h, n)
		}
	}
}
