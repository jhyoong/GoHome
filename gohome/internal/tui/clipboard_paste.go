package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
)

// clipboardReadTimeout is the time limit for one clipboard read.
const clipboardReadTimeout = 5 * time.Second

// errNoClipboardDir is returned for an image when no folder is set to save
// it in.
var errNoClipboardDir = errors.New("no folder for clipboard images")

// clipboardPasteMsg is the result of a clipboard read. paths holds the files
// to insert in the editor; err is set when nothing could be read.
type clipboardPasteMsg struct {
	paths []string
	err   error
}

// SetClipboardDir sets the folder where pasted images are saved.
func (m *Model) SetClipboardDir(dir string) { m.clipboardDir = dir }

// SetClipboardReader sets the function that reads the clipboard.
func (m *Model) SetClipboardReader(r func(context.Context) (clip.Content, error)) {
	m.readClipboard = r
}

// startClipboardPaste returns a command that reads the clipboard. It returns
// nil while an earlier read is still running. The read runs in the command, so
// Update never waits for it.
func (m *Model) startClipboardPaste() tea.Cmd {
	if m.clipboardBusy || m.readClipboard == nil {
		return nil
	}
	m.clipboardBusy = true
	read, dir := m.readClipboard, m.clipboardDir
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), clipboardReadTimeout)
		defer cancel()
		c, err := read(ctx)
		if err != nil {
			return clipboardPasteMsg{err: err}
		}
		if len(c.PNG) > 0 {
			if dir == "" {
				// Save would write into the working folder.
				return clipboardPasteMsg{err: errNoClipboardDir}
			}
			path, err := clip.Save(dir, c.PNG)
			if err != nil {
				return clipboardPasteMsg{err: err}
			}
			return clipboardPasteMsg{paths: []string{path}}
		}
		return clipboardPasteMsg{paths: c.Files}
	}
}

// handleClipboardPaste inserts the pasted paths in the editor, or sets a
// status message when the read failed.
func (m *Model) handleClipboardPaste(msg clipboardPasteMsg) {
	m.clipboardBusy = false
	switch {
	case msg.err == nil:
		m.editor.InsertToken(formatPastePaths(msg.paths, m.homeDir))
	case errors.Is(msg.err, clip.ErrEmpty):
		m.statusMsg = "No image or file in clipboard"
	case errors.Is(msg.err, clip.ErrNoTool):
		m.statusMsg = "Clipboard needs wl-paste or xclip"
	case errors.Is(msg.err, clip.ErrNoDisplay):
		m.statusMsg = "No clipboard on this machine"
	default:
		m.statusMsg = fmt.Sprintf("Clipboard read failed: %v", msg.err)
	}
}

// formatPastePaths shortens each path with home, quotes a path that holds a
// space or tab, and joins the paths with single spaces.
func formatPastePaths(paths []string, home string) string {
	out := make([]string, len(paths))
	for i, p := range paths {
		p = shortenPath(p, home)
		if strings.ContainsAny(p, " \t") {
			if strings.Contains(p, `"`) {
				p = "'" + p + "'"
			} else {
				p = `"` + p + `"`
			}
		}
		out[i] = p
	}
	return strings.Join(out, " ")
}
