package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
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

// shortenPath replaces a leading home directory prefix with "~".
func shortenPath(path, home string) string {
	if home != "" && strings.HasPrefix(path, home) {
		return "~" + path[len(home):]
	}
	return path
}

// statusBar renders the one-line bottom status bar for the given model state.
func (m *Model) statusBar() string {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return ""
	}

	modelDisplay := m.configName
	if modelDisplay == "" {
		modelDisplay = m.modelName
	}
	if modelDisplay == "" {
		modelDisplay = "?"
	}
	if m.modelName != "" && m.configName != "" && m.modelName != m.configName {
		modelDisplay = m.configName + " (" + m.modelName + ")"
	}

	used := contextTokens(sv.Usage)
	total := m.contextWindow

	bar := progressBar(used, total, 10)

	pct := 0
	if total > 0 {
		pct = int(float64(used) / float64(total) * 100)
		if pct > 100 {
			pct = 100
		}
	}

	project := m.projectDir
	if project == "" {
		project = m.focused
	}
	if m.gitBranch != "" {
		project += " (" + m.gitBranch + ")"
	}

	cwdDisplay := ""
	if m.cwd != "" {
		cwdDisplay = shortenPath(m.cwd, m.homeDir)
	}

	var segments []string
	segments = append(segments, project)
	if cwdDisplay != "" {
		segments = append(segments, cwdDisplay)
	}
	segments = append(segments, modelDisplay)
	segments = append(segments, fmt.Sprintf("%s %s/%s (%d%%)", bar, formatTokens(used), formatTokens(total), pct))

	line := strings.Join(segments, " · ")

	if m.yolo {
		line += " · " + yoloStyle.Render("[YOLO]")
	}
	if m.auto {
		line += " · " + autoStyle.Render("[AUTO]")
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

	if right != "" {
		leftW := VisualWidth(StripAnsi(line))
		rightW := VisualWidth(right)
		gap := m.winW - leftW - rightW
		if gap < 1 {
			gap = 1
		}
		line += fmt.Sprintf("%*s%s", gap, "", right)
	}

	return m.theme.StatusBar.Render(line)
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
