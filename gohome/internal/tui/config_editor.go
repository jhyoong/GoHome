package tui

import (
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// ConfigEditMsg is sent when the config editor process exits.
type ConfigEditMsg struct {
	Scope string
	Err   error
}

// openConfigEditor ensures the config file at path exists (creating it with the
// skeleton template if needed), then launches the user's preferred editor via
// tea.ExecProcess so Bubble Tea can suspend/resume the TUI.
func openConfigEditor(path, scope string) tea.Cmd {
	if err := config.EnsureConfigFile(path); err != nil {
		return func() tea.Msg {
			return ConfigEditMsg{Scope: scope, Err: err}
		}
	}

	return tea.ExecProcess(editorCmd(path), func(err error) tea.Msg {
		return ConfigEditMsg{Scope: scope, Err: err}
	})
}

// editorCmd builds the command that opens path in the user's editor. If the
// whole editor value is a program that can be found (a path with spaces, for
// example), it is run as is. Otherwise the value is split into words, so
// "code --wait" works. There is no shell quoting.
func editorCmd(path string) *exec.Cmd {
	editor := config.ResolveEditor()
	if _, err := exec.LookPath(editor); err == nil {
		return exec.Command(editor, path)
	}
	words := strings.Fields(editor)
	if len(words) == 0 {
		words = []string{""} // fails when run, with a clear error
	}
	return exec.Command(words[0], append(words[1:], path)...)
}
