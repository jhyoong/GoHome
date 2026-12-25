package tui

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
)

var yoloStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
var autoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)

func formatTokens(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	k := float64(n) / 1000.0
	k = math.Round(k*10) / 10
	return fmt.Sprintf("%.1fk", k)
}

func shortenPath(path, home string) string {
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

func (m *Model) statusBar() string {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return ""
	}

	configName := showLine(m.configName)
	modelDisplay := cmp.Or(configName, m.modelName, "?")
	if m.modelName != "" && configName != "" && m.modelName != configName {
		modelDisplay = configName + " (" + m.modelName + ")"
	}

	used := sv.Usage.Total()
	total := m.contextWindow

	bar := progressBar(used, total, 10)

	pct := 0
	if total > 0 {
		pct = min(int(float64(used)/float64(total)*100), 100)
	}

	project := m.focused
	if m.cwd != "" {
		project = filepath.Base(m.cwd)
	}
	if m.gitBranch != "" {
		project += " (" + m.gitBranch + ")"
	}

	cwdDisplay := shortenPath(m.cwd, m.homeDir)

	tokens := fmt.Sprintf("%s %s/%s (%d%%)", bar, formatTokens(used), formatTokens(total), pct)
	tags := ""
	if m.yolo {
		tags += " · " + yoloStyle.Render("[YOLO]")
	}
	if m.auto {
		tags += " · " + autoStyle.Render("[AUTO]")
	}

	var right string
	if !m.mouseHintUntil.IsZero() && m.now().Before(m.mouseHintUntil) {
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

	rightW := VisualWidth(right)
	avail := m.winW
	if right != "" {
		avail = m.winW - rightW - 1
	}
	if m.winW <= 0 {
		avail = math.MaxInt
	}
	line := fitStatusLeft(showLine(project), showLine(cwdDisplay), modelDisplay, tokens+tags, avail)

	if right != "" {
		gap := max(m.winW-VisualWidth(line)-rightW, 1)
		line += fmt.Sprintf("%*s%s", gap, "", right)
	}
	if m.winW > 0 {
		line = TruncateText(line, m.winW)
	}

	return tlTheme.StatusBar.Render(line)
}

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
	line = join(project, model, tokens)
	if VisualWidth(line) <= width {
		return line
	}
	if room := width - VisualWidth(join("x", model, tokens)) + 1; room >= 2 {
		return join(TruncateText(project, room-1)+"…", model, tokens)
	}
	line = join(model, tokens)
	if VisualWidth(line) <= width {
		return line
	}
	if room := width - VisualWidth(join("x", tokens)) + 1; room >= 2 {
		return join(TruncateText(model, room-1)+"…", tokens)
	}
	return TruncateText(tokens, width)
}

func (m *Model) navHints(sv *SessionView) []string {
	var hints []string
	if m.timelineHasKeys() && m.cursor >= 0 && m.cursor < len(sv.Timeline) {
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
