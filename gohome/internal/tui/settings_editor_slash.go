package tui

import (
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// openSettingsEditor reads the settings files with OpenConfig and shows the
// settings editor on tab.
func (m *Model) openSettingsEditor(tab int) error {
	files, err := m.slashCB.OpenConfig()
	if err != nil {
		return err
	}
	var e *SettingsEditor
	e = NewSettingsEditor(files, SettingsEditorOptions{
		OnClose: func() { m.activeModal = nil },
		OnSaved: func() tea.Cmd {
			m.reloadSettings(e.saveErr, e.wrote[tabProject] && e.skipped != nil, false)
			return nil
		},
		OnWizard:     func() { m.openConfigWizard(files) },
		OnExternal:   openConfigEditor,
		ThemeChoices: slices.Sorted(maps.Keys(style.Presets)),
	})
	if tab != e.tab {
		e.switchTab()
	}
	e.SetMaxH(m.approvalMaxHeight())
	m.activeModal = e
	return nil
}

// openConfigWizard replaces the settings editor with the setup wizard for
// the global file. A save reloads the settings.
func (m *Model) openConfigWizard(files ConfigFiles) {
	current, _ := config.ReadObject(files.GlobalPath)
	m.activeModal = NewConfigWizard(WizardOptions{
		Path:        files.GlobalPath,
		ProjectPath: files.ProjectPath,
		Current:     current,
	},
		func() { m.activeModal = nil },
		// The modal stays open for the denylist offer.
		func(string) { m.reloadSettings("", false, false) },
	)
}

// configEdited handles the return from $EDITOR: it reloads the settings and
// opens the settings editor again on the same tab, so hand edits show.
func (m *Model) configEdited(msg ConfigEditMsg) {
	if msg.Err != nil {
		m.statusMsg = "editor: " + msg.Err.Error()
		return
	}
	m.reloadSettings("", false, true)
	if m.slashCB.OpenConfig == nil {
		return
	}
	tab := tabGlobal
	if e, ok := m.activeModal.(*SettingsEditor); ok {
		tab = e.tab
	}
	if err := m.openSettingsEditor(tab); err != nil {
		m.statusMsg = "/config: " + err.Error()
	}
}

// reloadSettings applies the saved settings with ReloadSettings and reports
// the result in a notice. writeErr is why the project file was not written
// after the global file was. skippedProject reports that the project file
// was written but was skipped at startup, so the reload leaves it out until
// a restart. handEdit marks a reload after a hand edit in $EDITOR, when the
// editor saved nothing: a reload that changed nothing shows no notice. The
// session's model choice stays the default that /model marks while that
// model still exists.
func (m *Model) reloadSettings(writeErr string, skippedProject, handEdit bool) {
	if m.slashCB.ReloadSettings == nil {
		return
	}
	r, err := m.slashCB.ReloadSettings()
	if err != nil {
		if handEdit {
			m.ShowNotice("Settings not reloaded: " + err.Error())
		} else {
			m.ShowNotice("Settings saved, but reload failed: " + err.Error())
		}
		return
	}
	def := m.settings.DefaultModel
	m.SetSettings(r.Settings)
	if _, ok := r.Settings.ModelConfig[def]; ok {
		m.settings.DefaultModel = def
	}
	m.SetTheme(r.Settings.Theme)
	if r.Model != nil {
		m.SetActiveModel(r.Model.ConfigName, r.Model.ModelName, r.Model.ContextWindow)
	}
	if handEdit && !r.Changed && r.Notice == "" {
		return
	}
	text := "Settings saved and applied."
	switch {
	case writeErr != "":
		text = "Global settings saved; project file not written: " + strings.TrimSuffix(writeErr, ".") + "."
		if len(r.Restart) > 0 {
			text += " After restart: " + strings.Join(r.Restart, ", ") + "."
		}
	case skippedProject:
		text = "Settings saved. Project file changes apply after restart (it was skipped at startup)."
		if len(r.Restart) > 0 {
			text += " Also after restart: " + strings.Join(r.Restart, ", ") + "."
		}
	case len(r.Restart) > 0:
		text = "Settings saved. After restart: " + strings.Join(r.Restart, ", ") + "."
	}
	if r.Notice != "" {
		text += " " + r.Notice
	}
	m.ShowNotice(text)
}
