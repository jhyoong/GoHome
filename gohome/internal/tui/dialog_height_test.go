package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

var dialogSizes = [][2]int{{80, 24}, {80, 16}, {70, 20}, {60, 14}, {50, 12}, {41, 11}, {40, 24}, {40, 10}}

var dialogSurroundings = []struct {
	name                string
	tabs, warning, busy bool
}{
	{"plain", false, false, false},
	{"tabs", true, false, false},
	{"warning", false, true, false},
	{"all", true, true, true},
}

func surround(m *Model, tabs, warning, busy bool) {
	m.editor.SetValue("one\ntwo\nthree\nfour")
	if tabs {
		sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "t1", InputJSON: `{"task":"a"}`})
		sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "t1"})
	}
	if warning {
		m.mainSession().Usage = common.Usage{InputTokens: m.contextWindow}
	}
	if busy {
		m.StartRunForTest()
		m.setActivity("main", "Working")
		m.SetPendingMessages([]string{"q1", "q2", "q3"})
		m.statusMsg = strings.Repeat("status ", 20)
	}
}

func eachDialogFrame(t *testing.T, build func(t *testing.T, m *Model), want ...string) {
	t.Helper()
	for _, size := range dialogSizes {
		for _, s := range dialogSurroundings {
			t.Run(fmt.Sprintf("%dx%d %s", size[0], size[1], s.name), func(t *testing.T) {
				m := sizedModel(size[0], size[1])
				build(t, m)
				surround(m, s.tabs, s.warning, s.busy)
				frame := StripAnsi(m.render())
				if n := strings.Count(frame, "\n") + 1; n > size[1] {
					t.Errorf("%d lines, want at most %d:\n%s", n, size[1], frame)
				}
				for _, w := range want {
					if !strings.Contains(frame, w) && !strings.Contains(strings.Join(strings.Fields(frame), " "), w) {
						t.Errorf("no %q in:\n%s", w, frame)
					}
				}
			})
		}
	}
}

func showEditor(t *testing.T, m *Model, project string) *SettingsEditor {
	t.Helper()
	e, _ := newTestSettingsEditor(t, modelA, project)
	m.activeModal = e
	return e
}

func TestSettingsEditorFitsTheWindow(t *testing.T) {
	for _, c := range []struct {
		name  string
		build func(t *testing.T, e *SettingsEditor)
		want  []string
	}{
		{"first row", func(*testing.T, *SettingsEditor) {}, []string{"▸"}},
		{"last row", func(_ *testing.T, e *SettingsEditor) { e.move(1000) }, []string{"▸ Run setup wizard"}},
		{"wrong value", func(t *testing.T, e *SettingsEditor) {
			selectField(t, e, "contextWarnPct")
			e.HandleInput(seKey(tea.KeyEnter))
			seType(e, "x")
		}, []string{"▸", "✗"}},
		{"new name", func(_ *testing.T, e *SettingsEditor) {
			e.naming = &nameEdit{lineInput: lineInput{buf: "a"}, err: "already exists"}
		}, []string{"▸", "Name for the new", "✗ already exists"}},
		{"delete a model", func(t *testing.T, e *SettingsEditor) {
			openModel(t, e, "a")
			e.HandleInput(runeKey('x'))
		}, []string{"▸", "y/n"}},
		{"skipped project file", func(_ *testing.T, e *SettingsEditor) {
			e.skipped = errors.New(strings.Repeat("long reason ", 20))
			e.HandleInput(seKey(tea.KeyTab))
		}, []string{"▸"}},
		{"save", func(t *testing.T, e *SettingsEditor) {
			for _, r := range e.rows() {
				if r.kind == rowField {
					e.objs[tabGlobal][r.field.Path[0]] = json.RawMessage(`1`)
				}
			}
			e.openSave()
		}, []string{"[ Save ]"}},
		{"last save button", func(_ *testing.T, e *SettingsEditor) {
			e.openSave()
			e.saveErr = "the global settings: contextWindow is required"
			e.saveButton = saveButtonKeep
		}, []string{"[ Keep editing ]", "✗ the global"}},
		{"save error", func(_ *testing.T, e *SettingsEditor) {
			e.openSave()
			e.saveErr = "the global settings: contextWindow is required"
		}, []string{"[ Save ]", "✗ the global"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachDialogFrame(t, func(t *testing.T, m *Model) { c.build(t, showEditor(t, m, `{}`)) }, c.want...)
		})
	}
}

func TestSettingsEditorFitsWhenTabsAppear(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	m.SetSlashCallbacks(SlashCallbacks{OpenConfig: func() (ConfigFiles, error) { return files, nil }})
	m.handleSlashCommand("/config")
	m.render()
	surround(m, true, true, true)
	if n := strings.Count(m.render(), "\n") + 1; n > 24 {
		t.Errorf("%d lines, want at most 24", n)
	}
}

func repairOptions(dir string) WizardOptions {
	return WizardOptions{Path: dir + "/.gohome/settings.json", Repair: &WizardRepair{
		LoadErr:    errors.New("systemPrompt must be an object, not a string: " + strings.Repeat("detail ", 10)),
		BackupPath: dir + "/.gohome/settings.json.bak-20261206-171205",
	}}
}

func confirmWizard(opts WizardOptions) *ConfigWizard {
	w := NewConfigWizard(opts, func() {}, func(string) {})
	w.wire, w.baseURL, w.modelName = "anthropic", "http://192.168.1.20:8080", strings.Repeat("model-", 10)
	w.appendText = strings.Repeat("instructions ", 10)
	w.step = wizardStepConfirm
	w.buildStep()
	return w
}

func TestWizardConfirmFitsTheWindow(t *testing.T) {
	const home = "/Users/someone/with/a/long/path"
	buttons := []string{selMarker + "  Save", "   Cancel"}
	for _, c := range []struct {
		name string
		opts WizardOptions
		err  string
		want []string
	}{
		{"normal", WizardOptions{Path: home + "/settings.json"}, "", nil},
		{"repair", repairOptions(home), "", nil},
		{"error", repairOptions(home), "Save failed: the file is read-only", []string{"Save failed:", "read-only"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachDialogFrame(t, func(_ *testing.T, m *Model) {
				w := confirmWizard(c.opts)
				w.errMsg = c.err
				m.activeModal = w
			}, append(c.want, buttons...)...)
		})
	}
}

func TestWizardStepsFitTheWindow(t *testing.T) {
	for step := range stepTitles {
		t.Run(string(step), func(t *testing.T) {
			eachDialogFrame(t, func(_ *testing.T, m *Model) {
				w := confirmWizard(repairOptions("/home/me"))
				w.step = step
				w.buildStep()
				if w.selectList != nil {
					w.selectList.selected = len(w.selectList.filtered) - 1
				}
				w.errMsg = "wrong value"
				m.activeModal = w
			}, "wrong value")
		})
	}
}

func TestWizardListKeepsTheSelectedRow(t *testing.T) {
	eachDialogFrame(t, func(_ *testing.T, m *Model) {
		w := confirmWizard(repairOptions("/home/me"))
		w.step = wizardStepThemeSelection
		w.buildStep()
		w.selectList.selected = len(w.selectList.filtered) / 2
		m.activeModal = w
	}, selMarker+"  ")
}

func TestWizardSaysWhatItCut(t *testing.T) {
	m := sizedModel(80, 24)
	m.activeModal = confirmWizard(repairOptions("/home/me"))
	frame := StripAnsi(m.render())
	if !strings.Contains(frame, "Setup summary:") || !strings.Contains(frame, "more lines") {
		t.Errorf("no sign of the cut:\n%s", frame)
	}
}

func TestListsAndTokensFitALowWindow(t *testing.T) {
	configs, listings := map[string]config.ModelConfig{}, []session.Listing{}
	for i := range 14 {
		name := fmt.Sprintf("model-%02d", i)
		configs[name] = config.ModelConfig{ModelName: name}
		listings = append(listings, session.Listing{ID: name, Title: name})
	}
	for _, c := range []struct {
		command string
		want    string
	}{
		{"/model", selMarker + "  model-12"},
		{"/resume", selMarker + "  model-12"},
		{"/tokens", "Total"},
	} {
		for _, s := range dialogSurroundings {
			for h := 5; h <= 24; h++ {
				m := sizedModel(80, h)
				m.settings.ModelConfig = configs
				m.SetSlashCallbacks(SlashCallbacks{ListSessions: func() ([]session.Listing, error) { return listings, nil }})
				m.handleSlashCommand(c.command)
				surround(m, s.tabs, s.warning, s.busy)
				for range 12 {
					pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
				}
				frame := StripAnsi(m.render())
				if n := strings.Count(frame, "\n") + 1; n > h {
					t.Errorf("%s %s: %d lines, want at most %d:\n%s", c.command, s.name, n, h, frame)
				}
				if !strings.Contains(frame, c.want) {
					t.Errorf("%s %s, height %d: no %q in:\n%s", c.command, s.name, h, c.want, frame)
				}
			}
		}
	}
}
