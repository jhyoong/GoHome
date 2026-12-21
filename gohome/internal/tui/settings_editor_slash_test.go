package tui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// slashModelSettings returns settings with model configs names, default
// def.
func slashModelSettings(def string, names ...string) config.Settings {
	s := config.Settings{DefaultModel: def, ModelConfig: map[string]config.ModelConfig{}}
	for _, n := range names {
		s.ModelConfig[n] = config.ModelConfig{Wire: config.WireOpenAI, ModelName: "m-" + n, ContextWindow: 200000}
	}
	return s
}

// slashConfigFiles returns empty settings files in a temp folder.
func slashConfigFiles(t *testing.T) ConfigFiles {
	dir := t.TempDir()
	return ConfigFiles{
		GlobalPath:  filepath.Join(dir, "global.json"),
		ProjectPath: filepath.Join(dir, "project", "settings.json"),
		Global:      map[string]json.RawMessage{},
		Project:     map[string]json.RawMessage{},
	}
}

// modelSelectorText opens /model and returns its rendered text.
func modelSelectorText(t *testing.T, m *Model) string {
	t.Helper()
	m.handleSlashCommand("/model")
	if _, ok := m.activeModal.(*ModelSelectorComponent); !ok {
		t.Fatalf("activeModal = %T, want *ModelSelectorComponent", m.activeModal)
	}
	text := StripAnsi(strings.Join(m.activeModal.Render(80), "\n"))
	m.activeModal = nil
	return text
}

func TestConfigSlashOpensEditor(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	m.SetSlashCallbacks(SlashCallbacks{OpenConfig: func() (ConfigFiles, error) { return files, nil }})
	m.handleSlashCommand("/config")
	if _, ok := m.activeModal.(*SettingsEditor); !ok {
		t.Fatalf("activeModal = %T, want *SettingsEditor", m.activeModal)
	}
}

func TestConfigSlashOpenError(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSlashCallbacks(SlashCallbacks{OpenConfig: func() (ConfigFiles, error) { return ConfigFiles{}, errors.New("boom") }})
	m.handleSlashCommand("/config")
	if m.activeModal != nil || !strings.Contains(m.statusMsg, "boom") {
		t.Errorf("activeModal = %T, status %q", m.activeModal, m.statusMsg)
	}
}

func TestReloadNewModelVisibleToModelCmd(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(slashModelSettings("a", "a"))
	m.SetSlashCallbacks(SlashCallbacks{ReloadSettings: func() (Reloaded, error) {
		return Reloaded{Settings: slashModelSettings("a", "a", "b")}, nil
	}})
	m.reloadSettings("", false, false)
	if text := modelSelectorText(t, m); !strings.Contains(text, "b") || !strings.Contains(text, "m-b") {
		t.Errorf("/model does not list b:\n%s", text)
	}
	if got := lastNotice(m); got != "Settings saved and applied." {
		t.Errorf("notice = %q", got)
	}
}

func TestReloadKeepsSessionDefault(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(slashModelSettings("a", "a", "b"))
	m.SetSlashCallbacks(SlashCallbacks{
		SetModel: func(name string) (string, int, error) { return "m-" + name, 200000, nil },
		ReloadSettings: func() (Reloaded, error) {
			return Reloaded{Settings: slashModelSettings("a", "a", "b")}, nil
		},
	})
	m.handleSlashCommand("/model b")
	m.reloadSettings("", false, false)
	if text := modelSelectorText(t, m); !strings.Contains(text, "m-b (current)") {
		t.Errorf("/model does not mark b:\n%s", text)
	}

	// When the session's model is gone, the file default is used.
	m.SetSlashCallbacks(SlashCallbacks{ReloadSettings: func() (Reloaded, error) {
		return Reloaded{Settings: slashModelSettings("a", "a")}, nil
	}})
	m.reloadSettings("", false, false)
	if m.settings.DefaultModel != "a" {
		t.Errorf("DefaultModel = %q, want a", m.settings.DefaultModel)
	}
}

func TestReloadNotices(t *testing.T) {
	for _, c := range []struct {
		name string
		r    Reloaded
		err  error
		want string
	}{
		{"restart", Reloaded{Restart: []string{"shellTimeoutMs", "systemPrompt"}}, nil,
			"Settings saved. After restart: shellTimeoutMs, systemPrompt."},
		{"notice", Reloaded{Notice: `Active model "a" was removed from settings; pick another with /model.`}, nil,
			`Settings saved and applied. Active model "a" was removed from settings; pick another with /model.`},
		{"error", Reloaded{}, errors.New("bad file"), "Settings saved, but reload failed: bad file"},
		{"skipped project", Reloaded{}, nil,
			"Settings saved. Project file changes apply after restart (it was skipped at startup)."},
		{"skipped project restart", Reloaded{Restart: []string{"shellTimeoutMs"}}, nil,
			"Settings saved. Project file changes apply after restart (it was skipped at startup). Also after restart: shellTimeoutMs."},
		{"hand edit error", Reloaded{}, errors.New("bad file"), "Settings not reloaded: bad file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := sizedModel(80, 24)
			m.SetSlashCallbacks(SlashCallbacks{ReloadSettings: func() (Reloaded, error) { return c.r, c.err }})
			m.reloadSettings("", strings.HasPrefix(c.name, "skipped"), c.name == "hand edit error")
			if got := lastNotice(m); got != c.want {
				t.Errorf("notice = %q, want %q", got, c.want)
			}
		})
	}
}

func TestReloadSetsActiveModel(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSlashCallbacks(SlashCallbacks{ReloadSettings: func() (Reloaded, error) {
		return Reloaded{Settings: slashModelSettings("a", "a"), Model: &ActiveModel{ConfigName: "a", ModelName: "m-new", ContextWindow: 150000}}, nil
	}})
	m.reloadSettings("", false, false)
	if m.modelName != "m-new" || m.configName != "a" || m.contextWindow != 150000 {
		t.Errorf("active model = %q %q %d", m.configName, m.modelName, m.contextWindow)
	}
}

// Saving from /config writes the file and reloads.
func TestConfigSaveReloads(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	reloads := 0
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig: func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) {
			reloads++
			return Reloaded{}, nil
		},
	})
	m.handleSlashCommand("/config")
	e := m.activeModal.(*SettingsEditor)
	e.objs[tabGlobal]["contextWarnPct"] = json.RawMessage(`0.5`)
	pressKey(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if e.screen != screenSave {
		t.Fatalf("screen = %v, want the save dialog", e.screen)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if reloads != 1 {
		t.Errorf("reloads = %d, want 1", reloads)
	}
	if m.activeModal != nil {
		t.Errorf("activeModal = %T, want nil", m.activeModal)
	}
}

// Returning from $EDITOR reloads and reopens the editor on the same tab.
func TestConfigEditReturnReopens(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	opens, reloads := 0, 0
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig: func() (ConfigFiles, error) {
			opens++
			return files, nil
		},
		ReloadSettings: func() (Reloaded, error) {
			reloads++
			return Reloaded{}, nil
		},
	})
	m.handleSlashCommand("/config")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(ConfigEditMsg{})
	e, ok := m.activeModal.(*SettingsEditor)
	if !ok {
		t.Fatalf("activeModal = %T, want *SettingsEditor", m.activeModal)
	}
	if opens != 2 || reloads != 1 || e.tab != tabProject {
		t.Errorf("opens %d, reloads %d, tab %d", opens, reloads, e.tab)
	}

	// An editor error is shown and nothing reloads.
	m.Update(ConfigEditMsg{Err: errors.New("no editor")})
	if reloads != 1 || !strings.Contains(m.statusMsg, "no editor") {
		t.Errorf("reloads %d, status %q", reloads, m.statusMsg)
	}
}

func TestConfigWizardRow(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	m.SetSlashCallbacks(SlashCallbacks{OpenConfig: func() (ConfigFiles, error) { return files, nil }})
	m.handleSlashCommand("/config")
	e := m.activeModal.(*SettingsEditor)
	rows := e.rows()
	e.cursor = len(rows) - 1
	if rows[e.cursor].kind != rowWizard {
		t.Fatalf("last row = %+v, want the wizard row", rows[e.cursor])
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.activeModal.(*ConfigWizard); !ok {
		t.Fatalf("activeModal = %T, want *ConfigWizard", m.activeModal)
	}
}

// A project write that fails after the global write must not look applied.
func TestReloadPartialSaveNotice(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSlashCallbacks(SlashCallbacks{ReloadSettings: func() (Reloaded, error) {
		return Reloaded{Restart: []string{"shellTimeoutMs"}, Changed: true}, nil
	}})
	m.reloadSettings("permission denied", false, false)
	want := "Global settings saved; project file not written: permission denied. After restart: shellTimeoutMs."
	if got := lastNotice(m); got != want {
		t.Errorf("notice = %q, want %q", got, want)
	}
}

// Returning from $EDITOR with no change shows no notice.
func TestConfigEditReturnNoChange(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig:     func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) { return Reloaded{Restart: []string{"shellTimeoutMs"}}, nil },
	})
	m.handleSlashCommand("/config")
	m.Update(ConfigEditMsg{})
	if got := lastNotice(m); got != "" {
		t.Errorf("notice = %q, want none", got)
	}
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig:     func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) { return Reloaded{Changed: true}, nil },
	})
	m.Update(ConfigEditMsg{})
	if got := lastNotice(m); got != "Settings saved and applied." {
		t.Errorf("notice = %q", got)
	}
}

// Saving from /config when the project write fails still reloads, with the
// partial notice.
func TestConfigSavePartialReloads(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	blocker := filepath.Join(filepath.Dir(files.GlobalPath), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	files.ProjectPath = filepath.Join(blocker, "settings.json")
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig:     func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) { return Reloaded{Changed: true}, nil },
	})
	m.handleSlashCommand("/config")
	e := m.activeModal.(*SettingsEditor)
	e.objs[tabGlobal]["contextWarnPct"] = json.RawMessage(`0.5`)
	e.objs[tabProject]["contextWarnPct"] = json.RawMessage(`0.6`)
	pressKey(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := lastNotice(m); !strings.HasPrefix(got, "Global settings saved; project file not written: ") || strings.Contains(got, "applied") {
		t.Errorf("notice = %q", got)
	}
	if m.activeModal != e {
		t.Errorf("activeModal = %T, want the editor with the error", m.activeModal)
	}
}

// A project file skipped at startup is left out of the reload, so a save
// that writes it must say its changes apply after a restart.
func TestConfigSaveSkippedProjectNotice(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	files.ProjectSkipped = errors.New("bad project file")
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig:     func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) { return Reloaded{Changed: true}, nil },
	})
	m.handleSlashCommand("/config")
	e := m.activeModal.(*SettingsEditor)
	e.objs[tabProject]["contextWarnPct"] = json.RawMessage(`0.6`)
	pressKey(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	want := "Settings saved. Project file changes apply after restart (it was skipped at startup)."
	if got := lastNotice(m); got != want {
		t.Errorf("notice = %q, want %q", got, want)
	}
	// A global-only save does not mention the project file.
	m.handleSlashCommand("/config")
	e = m.activeModal.(*SettingsEditor)
	e.objs[tabGlobal]["contextWarnPct"] = json.RawMessage(`0.5`)
	pressKey(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := lastNotice(m); got != "Settings saved and applied." {
		t.Errorf("notice = %q", got)
	}
}

// A broken hand edit: the editor saved nothing, so the notice must not say
// it did.
func TestConfigEditReturnReloadError(t *testing.T) {
	m := sizedModel(80, 24)
	files := slashConfigFiles(t)
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig:     func() (ConfigFiles, error) { return files, nil },
		ReloadSettings: func() (Reloaded, error) { return Reloaded{}, errors.New("invalid JSON") },
	})
	m.handleSlashCommand("/config")
	m.Update(ConfigEditMsg{})
	if got := lastNotice(m); got != "Settings not reloaded: invalid JSON" {
		t.Errorf("notice = %q", got)
	}
}
