package tui

import (
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type ConfigEditMsg struct {
	Err error
}

func openConfigEditor(path string) tea.Cmd {
	if err := config.EnsureConfigFile(path); err != nil {
		return func() tea.Msg {
			return ConfigEditMsg{Err: err}
		}
	}

	return tea.ExecProcess(editorCmd(path), func(err error) tea.Msg {
		return ConfigEditMsg{Err: err}
	})
}

func editorCmd(path string) *exec.Cmd {
	editor := config.ResolveEditor()
	if _, err := exec.LookPath(editor); err == nil {
		return exec.Command(editor, path)
	}
	words := strings.Fields(editor)
	return exec.Command(words[0], append(words[1:], path)...)
}
