package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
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

var diskChanges = []struct {
	name, project, says string
	savesAfter          bool
	change              func(t *testing.T, f *saveFixture) error
}{
	{"changed", `{}`, "the global file changed on disk", true, func(_ *testing.T, f *saveFixture) error {
		return os.WriteFile(f.globalPath, []byte(outsideEdit), 0o600)
	}},
	{"only white space", `{}`, "the global file changed on disk", true, func(_ *testing.T, f *saveFixture) error {
		return os.WriteFile(f.globalPath, []byte(modelA+"\n"), 0o600)
	}},
	{"deleted", `{}`, "the global file changed on disk", false, func(_ *testing.T, f *saveFixture) error { return os.Remove(f.globalPath) }},
	{"broken", `{}`, "the global file changed on disk", false, func(_ *testing.T, f *saveFixture) error {
		return os.WriteFile(f.globalPath, []byte(`{bad`), 0o600)
	}},
	{"other file changed", `{}`, "the project file changed on disk", true, func(_ *testing.T, f *saveFixture) error {
		return os.WriteFile(f.projectPath, []byte(`{"maxShellTimeoutMs": 700000}`), 0o600)
	}},
	{"other file created", ``, "the project file changed on disk", true, func(_ *testing.T, f *saveFixture) error {
		return errors.Join(os.MkdirAll(filepath.Dir(f.projectPath), 0o700), os.WriteFile(f.projectPath, nil, 0o600))
	}},
	{"other file unreadable", `{}`, "the project file cannot be read", true, func(_ *testing.T, f *saveFixture) error {
		return errors.Join(os.Remove(f.projectPath), os.Mkdir(f.projectPath, 0o700))
	}},
	{"symlink target changed", `{}`, "the global file changed on disk", true, func(t *testing.T, f *saveFixture) error {
		target, err := os.Readlink(f.globalPath)
		if err != nil {
			t.Skip("symlinks need a privilege here")
		}
		return os.WriteFile(target, []byte(outsideEdit), 0o600)
	}},
}

func TestSaveOverAFileChangedOnDisk(t *testing.T) {
	for _, c := range diskChanges {
		t.Run(c.name, func(t *testing.T) {
			f := newSaveFixture(t, modelA, c.project)
			target := filepath.Join(t.TempDir(), "real.json")
			if strings.HasPrefix(c.name, "symlink") && os.Symlink(target, f.globalPath+".link") == nil {
				if err := errors.Join(os.Rename(f.globalPath, target), os.Rename(f.globalPath+".link", f.globalPath)); err != nil {
					t.Fatal(err)
				}
			}
			setField(t, f.e, "contextWarnPct", "0.5")
			f.e.HandleInput(seKey(tea.KeyTab))
			setField(t, f.e, "shellTimeoutMs", "60000")
			if err := c.change(t, f); err != nil {
				t.Fatal(err)
			}
			global, project := readFile(f.globalPath), readFile(f.projectPath)

			for range 2 {
				f.e.HandleInput(ctrlS)
				f.e.HandleInput(seKey(tea.KeyEnter))
				text := strings.Join(strings.Fields(strings.Join(editorLines(f.e, 200), " ")), " ")
				for _, want := range []string{"Nothing was saved: " + c.says, "drops your changes", "→ 0.5", "→ 60000", "r reload"} {
					if !strings.Contains(text, want) {
						t.Errorf("no %q in:\n%s", want, text)
					}
				}
				f.e.HandleInput(seKey(tea.KeyEsc))
				if f.e.screen != screenMain || !f.e.dirty(tabGlobal) || !f.e.dirty(tabProject) {
					t.Fatal("Esc does not go back to the edits")
				}
			}
			if f.saved != 0 || readFile(f.globalPath) != global || readFile(f.projectPath) != project {
				t.Fatal("a file was written")
			}

			f.e.HandleInput(ctrlS)
			f.e.HandleInput(seKey(tea.KeyEnter))
			f.e.HandleInput(seRune('r'))
			if f.e.screen != screenMain || f.e.tab != tabProject || f.e.dirty(tabGlobal) || f.e.dirty(tabProject) {
				t.Fatalf("after r: screen %d, tab %d, edits left", f.e.screen, f.e.tab)
			}
			f.e.HandleInput(seKey(tea.KeyTab))
			if !c.savesAfter {
				return
			}
			setField(t, f.e, "renderThrottleMs", "40")
			want := config.CloneObject(f.e.orig[tabGlobal])
			want["renderThrottleMs"] = json.RawMessage("40")
			if !jsonEqual(rawJSON(want), rawJSON(testObject(t, strings.Replace(global, "{", `{"renderThrottleMs": 40, `, 1)))) {
				t.Errorf("the editor does not hold the file on disk: %s", rawJSON(want))
			}
			f.e.HandleInput(ctrlS)
			f.e.HandleInput(seKey(tea.KeyEnter))
			if f.saved != 1 || !jsonEqual([]byte(readFile(f.globalPath)), rawJSON(want)) || readFile(f.projectPath) != project {
				t.Errorf("saved %d (%s)\nglobal %s\nproject %s", f.saved, f.e.saveErr, readFile(f.globalPath), readFile(f.projectPath))
			}
		})
	}
}

func TestReloadOfABrokenFileShowsItsError(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	overwrite(t, f.globalPath, `{bad`)
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	f.e.HandleInput(seRune('r'))
	if text := strings.Join(editorLines(f.e, 200), "\n"); !strings.Contains(text, "could not be read") || !strings.Contains(text, "Ctrl+E") {
		t.Errorf("after the reload:\n%s", text)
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
		f := manyChanges(t, 30)
		overwrite(t, f.globalPath, outsideEdit)
		f.e.HandleInput(ctrlS)
		f.e.HandleInput(seKey(tea.KeyEnter))
		m.activeModal = f.e
	}, "[ Save ]", "Nothing was saved", "drops your changes", "more ")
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
