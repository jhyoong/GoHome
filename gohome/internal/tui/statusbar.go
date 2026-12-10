package tui

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

var yoloStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
var autoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)

// formatTokens formats a token count as a human-friendly string.
// Values >= 1000 are rendered as "12.3k" (one decimal place).
func formatTokens(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	k := float64(n) / 1000.0
	// Round to 1 decimal.
	k = math.Round(k*10) / 10
	return fmt.Sprintf("%.1fk", k)
}

// contextTokens returns the tokens one request occupied: input, output and
// cache reads and writes.
func contextTokens(u common.Usage) int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// shortenPath replaces a leading home directory with "~". It shortens only
// the home itself or a path inside it: "/home/alice" is not under "/home/al".
// Trailing separators on home are ignored. A home that is a root, such as "/"
// or `C:\`, leaves the path unchanged.
func shortenPath(path, home string) string {
	// Only trailing separators are removed. filepath.Clean would also turn
	// "/" into `\` on Windows, and then a path written with "/" would not
	// match.
	h := home
	for len(h) > 0 && os.IsPathSeparator(h[len(h)-1]) {
		h = h[:len(h)-1]
	}
	if h == filepath.VolumeName(h) {
		return path
	}
	if path == h {
		return "~"
	}
	if strings.HasPrefix(path, h) && os.IsPathSeparator(path[len(h)]) {
		return "~" + path[len(h):]
	}
	return path
}

// statusBar renders the one-line bottom status bar for the given model state.
func (m *Model) statusBar() string {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return ""
	}

	modelDisplay := cmp.Or(m.configName, m.modelName, "?")
	if m.modelName != "" && m.configName != "" && m.modelName != m.configName {
		modelDisplay = m.configName + " (" + m.modelName + ")"
	}

	used := contextTokens(sv.Usage)
	total := m.contextWindow

	bar := progressBar(used, total, 10)

	pct := 0
	if total > 0 {
		pct = min(int(float64(used)/float64(total)*100), 100)
	}

	project := cmp.Or(m.projectDir, m.focused)
	if m.gitBranch != "" {
		project += " (" + m.gitBranch + ")"
	}

	cwdDisplay := ""
	if m.cwd != "" {
		cwdDisplay = shortenPath(m.cwd, m.homeDir)
	}

	tokens := fmt.Sprintf("%s %s/%s (%d%%)", bar, formatTokens(used), formatTokens(total), pct)
	tags := ""
	if m.yolo {
		tags += " · " + yoloStyle.Render("[YOLO]")
	}
	if m.auto {
		tags += " · " + autoStyle.Render("[AUTO]")
	}

	var right string
	if m.activeApproval != nil && m.activeApproval.sudoStage {
		right = "sudo password needed"
	} else if !m.mouseHintUntil.IsZero() && time.Now().Before(m.mouseHintUntil) {
		right = mouseHintText(m.termProgram, m.goos)
	} else {
		var parts []string
		if !m.chat.IsAutoScroll() {
			currentLine, totalLines := m.chat.ScrollInfo(m.winW)
			scrollPct := 0
			if totalLines > 0 {
				scrollPct = int(float64(currentLine) / float64(totalLines) * 100)
			}
			parts = append(parts, fmt.Sprintf("Ln %d/%d (%d%%)", currentLine, totalLines, scrollPct))
		}
		parts = append(parts, m.navHints(sv)...)
		right = strings.Join(parts, " · ")
	}

	// The right part is measured first; the left part is shortened to fit
	// the rest of the line. A zero width (size not known yet) keeps it whole.
	rightW := VisualWidth(right)
	avail := m.winW
	if right != "" {
		avail = m.winW - rightW - 1
	}
	if m.winW <= 0 {
		avail = math.MaxInt
	}
	line := fitStatusLeft(project, cwdDisplay, modelDisplay, tokens+tags, avail)

	if right != "" {
		gap := max(m.winW-VisualWidth(line)-rightW, 1)
		line += fmt.Sprintf("%*s%s", gap, "", right)
	}
	if m.winW > 0 {
		line = TruncateText(line, m.winW)
	}

	return m.theme.StatusBar.Render(line)
}

// fitStatusLeft joins the left status bar segments so they fit in width
// columns. It drops the cwd first, then shortens the project, then the
// model, and cuts the token bar (with the mode tags) last.
func fitStatusLeft(project, cwd, model, tokens string, width int) string {
	join := func(parts ...string) string {
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		return strings.Join(kept, " · ")
	}
	line := join(project, cwd, model, tokens)
	if VisualWidth(line) <= width {
		return line
	}
	// Without the cwd.
	line = join(project, model, tokens)
	if VisualWidth(line) <= width {
		return line
	}
	// Shorten the project, keeping at least one letter and the ellipsis.
	if room := width - VisualWidth(join("x", model, tokens)) + 1; room >= 2 {
		return join(TruncateText(project, room-1)+"…", model, tokens)
	}
	// Drop the project, then shorten the model.
	line = join(model, tokens)
	if VisualWidth(line) <= width {
		return line
	}
	if room := width - VisualWidth(join("x", tokens)) + 1; room >= 2 {
		return join(TruncateText(model, room-1)+"…", tokens)
	}
	return TruncateText(tokens, width)
}

// navHints returns the view navigation hints for the status bar: Enter on a
// subagent line with a child, and Left in a child view.
func (m *Model) navHints(sv *SessionView) []string {
	var hints []string
	if strings.TrimSpace(m.editor.Value()) == "" && m.cursor >= 0 && m.cursor < len(sv.Timeline) {
		e := &sv.Timeline[m.cursor]
		if e.Kind == KindTool && e.ToolName == "subagent" && m.sessions[e.ChildSessionID] != nil {
			hints = append(hints, "enter to open")
		}
	}
	if sv.Depth > 0 {
		hints = append(hints, "← back")
	}
	return hints
}

// mouseHintText says which key to hold to select text while mouse capture is on.
func mouseHintText(termProgram, goos string) string {
	switch {
	case termProgram == "vscode" && goos == "darwin":
		return "Hold Option to select text (needs VS Code setting terminal.integrated.macOptionClickForcesSelection, or use /mouse)"
	case termProgram == "Apple_Terminal":
		return "Hold Fn to select text"
	case termProgram == "iTerm.app":
		return "Hold Option to select text"
	}
	return "Hold Shift to select text"
}
