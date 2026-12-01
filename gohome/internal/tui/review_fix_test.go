package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// The selection band must be clearly different from the neutral gray user
// band, so it must not be a grayscale color (232-255).
func TestDefaultTimeline_SelectionBandNotGray(t *testing.T) {
	bg, ok := style.DefaultTimeline().SelectionBand.GetBackground().(lipgloss.Color)
	if !ok {
		t.Fatal("SelectionBand background is not a lipgloss.Color")
	}
	n := 0
	for _, r := range string(bg) {
		n = n*10 + int(r-'0')
	}
	if n >= 232 {
		t.Errorf("SelectionBand = %s, a grayscale color like the user band", bg)
	}
}

func TestChat_ToolErrorMultiLineIsRed(t *testing.T) {
	withTrueColor(t)
	seq, _, _ := strings.Cut(tlTheme.ErrText.Render("x"), "x")
	for _, expanded := range []bool{false, true} {
		e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"make"}`,
			ToolResult: "error: x\nfailed y", Status: "error", Expanded: expanded}
		for _, l := range renderOne(e, 80) {
			p := StripAnsi(l)
			if (strings.Contains(p, "error: x") || strings.Contains(p, "failed y")) && !strings.Contains(l, seq) {
				t.Errorf("expanded=%v: error line not red: %q", expanded, l)
			}
		}
	}
}

func TestChat_ShadowHeaderDimmed(t *testing.T) {
	withTrueColor(t)
	e := TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: "x", Status: "success", Shadow: true}
	header := renderOne(e, 80)[0]
	bold, _, _ := strings.Cut(tlTheme.ToolName.Render("x"), "x")
	if strings.Contains(header, bold) {
		t.Errorf("shadow header keeps bold tool name: %q", header)
	}
	shadow, _, _ := strings.Cut(tlTheme.Shadow.Render("x"), "x")
	if !strings.Contains(header, shadow+"shell") {
		t.Errorf("shadow tool name not dimmed: %q", header)
	}
}
