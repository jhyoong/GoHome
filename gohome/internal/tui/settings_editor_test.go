package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

// testObject parses a JSON object for a test, or returns nil for "".
func testObject(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	if s == "" {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func newTestSettingsEditor(t *testing.T, global, project string) (*SettingsEditor, *bool) {
	t.Helper()
	closed := false
	e := NewSettingsEditor(ConfigFiles{
		GlobalPath:  "/home/u/.gohome/settings.json",
		ProjectPath: "/work/.gohome/settings.json",
		Global:      testObject(t, global),
		Project:     testObject(t, project),
	}, SettingsEditorOptions{OnClose: func() { closed = true }})
	return e, &closed
}

// editorLines renders e as plain text: no colour and no attributes.
func editorLines(e *SettingsEditor, width int) []string {
	lines := e.Render(width)
	for i, l := range lines {
		lines[i] = ansi.Strip(tuitest.NoColor(l))
	}
	return lines
}

// editorRow returns the rendered row whose label is label.
func editorRow(t *testing.T, e *SettingsEditor, label string) string {
	t.Helper()
	for _, l := range editorLines(e, 100) {
		f := strings.Fields(strings.TrimPrefix(l, " ▸"))
		if len(f) > 0 && f[0] == label {
			return l
		}
	}
	t.Fatalf("no row %q", label)
	return ""
}

// footerLines returns the lines after the last separator line.
func footerLines(lines []string) []string {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "─") {
			return lines[i+1:]
		}
	}
	return nil
}

func seKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func TestSettingsEditorGreyRows(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"shellTimeoutMs": 60000}`, `{}`)
	row := editorRow(t, e, "shellTimeoutMs")
	if !strings.Contains(row, "60000") || strings.Contains(row, "(default)") {
		t.Errorf("global shellTimeoutMs row = %q", row)
	}
	row = editorRow(t, e, "maxShellTimeoutMs")
	if !strings.Contains(row, "600000") || !strings.Contains(row, "(default)") {
		t.Errorf("global maxShellTimeoutMs row = %q", row)
	}
	e.HandleInput(seKey(tea.KeyTab))
	row = editorRow(t, e, "shellTimeoutMs")
	if !strings.Contains(row, "60000") || !strings.Contains(row, "(global)") {
		t.Errorf("project shellTimeoutMs row = %q", row)
	}
}

func TestSettingsEditorRestartMarker(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	if row := strings.TrimRight(editorRow(t, e, "shellTimeoutMs"), " "); !strings.HasSuffix(row, "⟳") {
		t.Errorf("shellTimeoutMs row does not end with ⟳: %q", row)
	}
	if row := editorRow(t, e, "contextWarnPct"); strings.Contains(row, "⟳") {
		t.Errorf("contextWarnPct row has ⟳: %q", row)
	}
	// A heading whose fields all need a restart carries ⟳ too.
	for _, l := range editorLines(e, 100) {
		if strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(l), "⟳")) == "SHELL" {
			if !strings.HasSuffix(strings.TrimSpace(l), "⟳") {
				t.Errorf("SHELL heading has no ⟳: %q", l)
			}
		}
		if strings.HasPrefix(strings.TrimSpace(l), "CONTEXT") && strings.HasSuffix(strings.TrimSpace(l), "⟳") {
			t.Errorf("CONTEXT heading has ⟳: %q", l)
		}
	}
}

const (
	mainFooter1 = "↑↓ move │ Tab switch file │ Enter edit │ Del unset │ Ctrl+S save │ Esc close"
	mainFooter2 = "⟳ applies after restart │ grey = not set in this file │ ● unsaved"
)

func TestSettingsEditorFooter(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	lines := editorLines(e, 100)
	n := len(lines)
	if lines[n-2] != mainFooter1 {
		t.Errorf("footer line 1 = %q", lines[n-2])
	}
	if lines[n-1] != mainFooter2 {
		t.Errorf("footer line 2 = %q", lines[n-1])
	}
}

func TestSettingsEditorFooterWraps(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	pairs := append(strings.Split(mainFooter1, " │ "), strings.Split(mainFooter2, " │ ")...)
	foot := footerLines(editorLines(e, 40))
	if len(foot) < 3 {
		t.Fatalf("footer did not wrap: %q", foot)
	}
	for _, l := range foot {
		if w := ansi.StringWidth(l); w > 40 {
			t.Errorf("footer line wider than 40 (%d): %q", w, l)
		}
		for _, p := range strings.Split(l, " │ ") {
			if !slices.Contains(pairs, p) {
				t.Errorf("footer line %q splits a pair: %q", l, p)
			}
		}
	}
}

func TestSettingsEditorScrollKeepsSelection(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	e.SetMaxH(10)
	for i := range 25 {
		e.HandleInput(seKey(tea.KeyDown))
		lines := editorLines(e, 100)
		if len(lines) > 10 {
			t.Fatalf("after %d downs: %d lines, want at most 10", i+1, len(lines))
		}
		if !strings.Contains(strings.Join(lines, "\n"), "▸") {
			t.Fatalf("after %d downs the selected row is not shown:\n%s", i+1, strings.Join(lines, "\n"))
		}
	}
	// Back up again.
	for range 25 {
		e.HandleInput(seKey(tea.KeyUp))
	}
	if !strings.Contains(strings.Join(editorLines(e, 100), "\n"), "▸") {
		t.Fatal("selected row lost after moving up")
	}
	e.HandleInput(seKey(tea.KeyPgDown))
	if !strings.Contains(strings.Join(editorLines(e, 100), "\n"), "▸") {
		t.Fatal("selected row lost after PgDn")
	}
}

func TestSettingsEditorFileError(t *testing.T) {
	e := NewSettingsEditor(ConfigFiles{
		GlobalPath: "/home/u/.gohome/settings.json",
		GlobalErr:  errors.New("invalid character '}' at offset 12"),
		Project:    map[string]json.RawMessage{},
	}, SettingsEditorOptions{})
	before := strings.Join(editorLines(e, 100), "\n")
	if !strings.Contains(before, "invalid character '}' at offset 12") {
		t.Errorf("error not shown:\n%s", before)
	}
	if !strings.Contains(before, "Ctrl+E") {
		t.Errorf("no Ctrl+E hint:\n%s", before)
	}
	e.HandleInput(seKey(tea.KeyDown))
	if after := strings.Join(editorLines(e, 100), "\n"); after != before {
		t.Errorf("Down changed the error tab:\n%s", after)
	}
}

func TestSettingsEditorSkippedBanner(t *testing.T) {
	e := NewSettingsEditor(ConfigFiles{
		Global:         map[string]json.RawMessage{},
		Project:        map[string]json.RawMessage{"shellTimeoutMs": json.RawMessage(`"x"`)},
		ProjectSkipped: errors.New("shellTimeoutMs: not a number"),
	}, SettingsEditorOptions{})
	want := "⟳ This file was skipped at startup (shellTimeoutMs: not a number). Fixes apply after restart."
	if out := strings.Join(editorLines(e, 100), "\n"); strings.Contains(out, want) {
		t.Errorf("banner shown on the Global tab")
	}
	e.HandleInput(seKey(tea.KeyTab))
	if out := strings.Join(editorLines(e, 100), "\n"); !strings.Contains(out, want) {
		t.Errorf("no banner:\n%s", out)
	}
}

func TestSettingsEditorModelRows(t *testing.T) {
	global := `{"defaultModel": "claude", "modelConfig": {
		"claude": {"wire": "anthropic", "modelName": "claude-sonnet-5-5"},
		"local-qwen": {"wire": "openai", "modelName": "qwen3-32b"}}}`
	project := `{"modelConfig": {"local-qwen": {"maxTokens": 4000, "contextWindow": 32000}}}`
	e, _ := newTestSettingsEditor(t, global, project)
	row := editorRow(t, e, "claude")
	if !strings.Contains(row, "anthropic · claude-sonnet-5-5") || !strings.Contains(row, "★ default") {
		t.Errorf("claude row = %q", row)
	}
	if strings.Contains(editorRow(t, e, "local-qwen"), "★") {
		t.Errorf("local-qwen marked default")
	}
	editorRow(t, e, "+")
	editorRow(t, e, "Run")

	e.HandleInput(seKey(tea.KeyTab))
	if row := editorRow(t, e, "claude"); !strings.Contains(row, "(global)") {
		t.Errorf("project claude row = %q", row)
	}
	if row := editorRow(t, e, "local-qwen"); !strings.Contains(row, "2 fields overridden") {
		t.Errorf("project local-qwen row = %q", row)
	}
}

func TestSettingsEditorEscCloses(t *testing.T) {
	e, closed := newTestSettingsEditor(t, `{}`, "")
	e.HandleInput(seKey(tea.KeyEsc))
	if !*closed {
		t.Error("Esc did not close")
	}
}

func TestSettingsEditorUnsavedMarkers(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"shellTimeoutMs": 60000}`, `{}`)
	e.objs[0]["shellTimeoutMs"] = json.RawMessage(`70000`)
	if row := editorRow(t, e, "shellTimeoutMs"); !strings.Contains(row, "●") {
		t.Errorf("changed row has no ●: %q", row)
	}
	if row := editorRow(t, e, "maxShellTimeoutMs"); strings.Contains(row, "●") {
		t.Errorf("unchanged row has ●: %q", row)
	}
	if head := editorLines(e, 100)[0]; !strings.Contains(head, "Global ●") || strings.Contains(head, "Project ●") {
		t.Errorf("header = %q", head)
	}
}

func TestSettingsEditorExternalFooter(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{}`, `{}`)
	for e.current().field.Label != "systemPrompt" {
		e.HandleInput(seKey(tea.KeyDown))
	}
	foot := strings.Join(footerLines(editorLines(e, 100)), "\n")
	if !strings.Contains(foot, "Ctrl+E edit in $EDITOR") {
		t.Errorf("footer = %q", foot)
	}
}

// The model row markers fit in full at 80 columns.
func TestModelRowMarkersFit(t *testing.T) {
	e, _ := newTestSettingsEditor(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"anthropic","baseURL":"u","modelName":"claude-sonnet-5-5","contextWindow":200000},"b":{"wire":"openai","baseURL":"u","modelName":"qwen3-32b","contextWindow":1}}}`,
		`{"modelConfig":{"b":{"contextWindow":65536}}}`)
	e.HandleInput(seKey(tea.KeyTab))
	text := StripAnsi(strings.Join(e.Render(80), "\n"))
	for _, want := range []string{"(global) ★ default", "1 field overridden", "claude-sonnet-5-5"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}
