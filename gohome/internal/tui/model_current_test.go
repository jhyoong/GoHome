package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func currentModel(t *testing.T, m *Model) string {
	t.Helper()
	var names []string
	for line := range strings.SplitSeq(modelSelectorText(t, m), "\n") {
		if strings.Contains(line, "(current)") {
			names = append(names, strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), selMarker))[0])
		}
	}
	return strings.Join(names, ",")
}

func startedWith(active string, s config.Settings) *Model {
	m := sizedModel(80, 24)
	m.SetSettings(s)
	m.SetActiveModel(active, "m-"+active, 200000)
	return m
}

func TestModelListMarksTheActiveModel(t *testing.T) {
	both := slashModelSettings("a", "a", "b")
	reload := func(m *Model, s config.Settings) {
		m.SetSlashCallbacks(SlashCallbacks{
			SetModel:       func(name string) (string, int, error) { return "m-" + name, 200000, nil },
			ReloadSettings: func() (Reloaded, error) { return Reloaded{Settings: s}, nil },
		})
		m.reloadSettings("", false, false)
	}
	for _, c := range []struct {
		name string
		do   func(m *Model)
		want string
	}{
		{"started with --model b", func(*Model) {}, "b"},
		{"switched", func(m *Model) {
			reload(m, both)
			m.handleSlashCommand("/model a")
		}, "a"},
		{"after a save", func(m *Model) { reload(m, both) }, "b"},
		{"after a save with a new default", func(m *Model) { reload(m, slashModelSettings("c", "a", "b", "c")) }, "b"},
		{"after a rename of the active model", func(m *Model) { reload(m, slashModelSettings("c", "a", "c")) }, ""},
		{"after a delete of the active model", func(m *Model) { reload(m, slashModelSettings("a", "a")) }, ""},
		{"resumed", func(m *Model) { m.LoadResumedSession("old", nil, nil) }, "b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := startedWith("b", both)
			c.do(m)
			if got := currentModel(t, m); got != c.want {
				t.Errorf("current = %q, want %q", got, c.want)
			}
		})
	}
}

func TestModelSwitchKeepsTheDefaultSetting(t *testing.T) {
	m := startedWith("a", slashModelSettings("a", "a", "b"))
	m.SetSlashCallbacks(SlashCallbacks{SetModel: func(name string) (string, int, error) { return "m-" + name, 200000, nil }})
	m.handleSlashCommand("/model b")
	if m.settings.DefaultModel != "a" {
		t.Errorf("DefaultModel = %q, want a", m.settings.DefaultModel)
	}
}
