package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const outsideEdit = `{"defaultModel": "a", "retry": {"mode": "fixed"}, "modelConfig": {"a": {"wire": "openai", "baseURL": "http://h", "modelName": "m", "contextWindow": 200000}}}`

func overwrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "no file"
	}
	return string(data)
}

func TestSaveRefusesAFileChangedOnDisk(t *testing.T) {
	for _, c := range []struct {
		name    string
		project string
		change  func(t *testing.T, f *saveFixture)
	}{
		{"edited", `{}`, func(t *testing.T, f *saveFixture) { overwrite(t, f.globalPath, outsideEdit) }},
		{"only white space", `{}`, func(t *testing.T, f *saveFixture) { overwrite(t, f.globalPath, modelA+"\n") }},
		{"deleted", `{}`, func(t *testing.T, f *saveFixture) {
			if err := os.Remove(f.globalPath); err != nil {
				t.Fatal(err)
			}
		}},
		{"other file edited", `{}`, func(t *testing.T, f *saveFixture) { overwrite(t, f.projectPath, `{"shellTimeoutMs": 1000}`) }},
		{"other file created", ``, func(t *testing.T, f *saveFixture) {
			if err := os.MkdirAll(filepath.Dir(f.projectPath), 0o700); err != nil {
				t.Fatal(err)
			}
			overwrite(t, f.projectPath, "")
		}},
		{"broken", `{}`, func(t *testing.T, f *saveFixture) { overwrite(t, f.globalPath, `{bad`) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newSaveFixture(t, modelA, c.project)
			setField(t, f.e, "contextWarnPct", "0.5")
			c.change(t, f)
			global, project := readFile(f.globalPath), readFile(f.projectPath)
			f.e.HandleInput(ctrlS)
			f.e.HandleInput(seKey(tea.KeyEnter))
			if readFile(f.globalPath) != global || readFile(f.projectPath) != project {
				t.Error("a file was written")
			}
			text := strings.Join(editorLines(f.e, 200), "\n")
			if f.saved != 0 || f.closed != 0 || !strings.Contains(text, "changed on disk") || !strings.Contains(text, "Press r") {
				t.Errorf("saved %d, closed %d:\n%s", f.saved, f.closed, text)
			}
		})
	}
}

func TestReloadKeepsUnsavedEdits(t *testing.T) {
	f := newSaveFixture(t, modelA, `{"shellTimeoutMs": 60000}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(seKey(tea.KeyTab))
	selectField(t, f.e, "shellTimeoutMs")
	f.e.HandleInput(seKey(tea.KeyDelete))
	overwrite(t, f.globalPath, outsideEdit)
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	f.e.HandleInput(seRune('r'))
	if text := strings.Join(editorLines(f.e, 200), "\n"); f.e.screen != screenSave || strings.Contains(text, "✗") ||
		!strings.Contains(text, "contextWarnPct  (unset) → 0.5") {
		t.Fatalf("after the reload:\n%s", text)
	}
	f.e.HandleInput(seKey(tea.KeyEnter))
	if f.saved != 1 {
		t.Fatalf("saved = %d: %s", f.saved, f.e.saveErr)
	}
	if got := fileValue(t, f.globalPath, "retry", "mode"); got != `"fixed"` {
		t.Errorf("outside edit lost: retry.mode = %q", got)
	}
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" {
		t.Errorf("own edit lost: contextWarnPct = %q", got)
	}
	if got := fileValue(t, f.projectPath, "shellTimeoutMs"); got != "" {
		t.Errorf("own removal lost: shellTimeoutMs = %q", got)
	}
}

func TestReloadOfABrokenFileKeepsTheDialog(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	overwrite(t, f.globalPath, `{bad`)
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	f.e.HandleInput(seRune('r'))
	if text := strings.Join(editorLines(f.e, 200), "\n"); !strings.Contains(text, "not a valid JSON object") || !strings.Contains(text, "r reload") {
		t.Fatalf("after the first reload:\n%s", text)
	}
	overwrite(t, f.globalPath, outsideEdit)
	f.e.HandleInput(seRune('r'))
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "contextWarnPct"); f.saved != 1 || got != "0.5" {
		t.Errorf("saved %d, contextWarnPct = %q", f.saved, got)
	}
}

func TestReloadKeyOnlyAfterAChange(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	if text := strings.Join(editorLines(f.e, 200), "\n"); strings.Contains(text, "reload") {
		t.Errorf("reload offered:\n%s", text)
	}
}

func TestSaveThroughASymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege")
	}
	f := newSaveFixture(t, modelA, `{}`)
	target := filepath.Join(t.TempDir(), "real.json")
	overwrite(t, target, modelA)
	if err := errors.Join(os.Remove(f.globalPath), os.Symlink(target, f.globalPath)); err != nil {
		t.Fatal(err)
	}
	setField(t, f.e, "contextWarnPct", "0.5")
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, target, "contextWarnPct"); f.saved != 1 || got != "0.5" {
		t.Errorf("saved %d (%s), contextWarnPct = %q", f.saved, f.e.saveErr, got)
	}
	setField(t, f.e, "contextWarnPct", "0.6")
	overwrite(t, target, outsideEdit)
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	if f.saved != 1 || readFile(target) != outsideEdit {
		t.Errorf("saved %d, a change of the target was overwritten", f.saved)
	}
}

func TestReloadErrorFitsTheWindow(t *testing.T) {
	eachDialogFrame(t, func(t *testing.T, m *Model) {
		f := newSaveFixture(t, modelA, `{}`)
		setField(t, f.e, "contextWarnPct", "0.5")
		overwrite(t, f.globalPath, outsideEdit)
		f.e.HandleInput(ctrlS)
		f.e.HandleInput(seKey(tea.KeyEnter))
		m.activeModal = f.e
	}, "[ Save ]", "Press r")
}

func TestEditorErrorReadsTheFilesAgain(t *testing.T) {
	m := sizedModel(80, 24)
	f := newSaveFixture(t, modelA, `{}`)
	reloads := 0
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig: func() (ConfigFiles, error) { return f.files(t), nil },
		ReloadSettings: func() (Reloaded, error) {
			reloads++
			return Reloaded{}, nil
		},
	})
	m.handleSlashCommand("/config")
	overwrite(t, f.globalPath, outsideEdit)
	m.Update(ConfigEditMsg{Err: fmt.Errorf("exit status 1")})
	e := m.activeModal.(*SettingsEditor)
	if text := strings.Join(editorLines(e, 100), "\n"); reloads != 1 || !strings.Contains(text, "fixed") {
		t.Errorf("reloads %d, old values shown:\n%s", reloads, text)
	}
	if !strings.Contains(m.statusMsg, "exit status 1") {
		t.Errorf("status = %q", m.statusMsg)
	}
}

func TestReplayFields(t *testing.T) {
	const was = `{"m": {"a": {"x": 1, "y": 1}, "old": {"x": 1}}, "same": 1, "retry": {"mode": "fixed"}}`
	const now = `{"m": {"a": {"x": 2}, "new": {}}, "same": 1}`
	const onDisk = `{"m": {"a": {"x": 9, "y": 1, "z": 3}, "old": {"x": 1}}, "same": 7, "extra": 8, "retry": {"mode": "fixed", "baseMs": 5}}`
	got := testObject(t, onDisk)
	replayFields(got, nil, testObject(t, was), testObject(t, now))
	want := testObject(t, `{"m": {"a": {"x": 2, "z": 3}, "new": {}}, "same": 7, "extra": 8, "retry": {"baseMs": 5}}`)
	a, b := rawJSON(got), rawJSON(want)
	if !jsonEqual(a, b) {
		t.Errorf("got %s, want %s", a, b)
	}
}

func TestReloadWithAFileBrokenFromTheStart(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	overwrite(t, f.projectPath, `{bad`)
	files := ReadConfigFiles(f.globalPath, f.projectPath)
	files.ProjectSkipped = files.ProjectErr
	e := NewSettingsEditor(files, SettingsEditorOptions{})
	setField(t, e, "contextWarnPct", "0.5")
	overwrite(t, f.globalPath, outsideEdit)
	e.HandleInput(ctrlS)
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seRune('r'))
	e.HandleInput(seKey(tea.KeyEnter))
	if got := fileValue(t, f.globalPath, "contextWarnPct"); got != "0.5" || readFile(f.projectPath) != `{bad` {
		t.Errorf("contextWarnPct = %q, error %q", got, e.saveErr)
	}
}
