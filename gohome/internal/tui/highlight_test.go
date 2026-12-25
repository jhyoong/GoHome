package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

const reverseSeq = "\x1b[7m"

func openSeq(st lipgloss.Style) string {
	seq, _, _ := strings.Cut(st.Render("x"), "x")
	return seq
}

func TestMarkdown_InlineCodeUsesChip(t *testing.T) {
	out := strings.Join(RenderMarkdown("use `Parse` here", 80), "\n")
	if strings.Contains(out, reverseSeq) {
		t.Errorf("inline code uses reverse video: %q", out)
	}
	seq := openSeq(tlTheme.InlineCode)
	if seq == "" || !strings.Contains(out, seq+"Parse") {
		t.Errorf("inline code not in InlineCode style: %q", out)
	}
}

func TestSelectList_SelectedUsesBand(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	lines := sl.Render(60)
	var sel string
	for _, l := range lines {
		if strings.HasPrefix(StripAnsi(l), "› ") {
			sel = l
		}
	}
	if sel == "" {
		t.Fatalf("no selected row with › marker: %q", lines)
	}
	if strings.Contains(sel, reverseSeq) || !strings.Contains(sel, openSeq(tlTheme.SelectionBand)) {
		t.Errorf("selected row not in selection band: %q", sel)
	}
	if w := VisualWidth(StripAnsi(sel)); w != 60 {
		t.Errorf("selected row width = %d, want 60", w)
	}
}

func TestFileSearch_SelectedUsesBand(t *testing.T) {
	p := NewFileSearchPopup()
	p.SetResults("", []ScoredResult{{Path: "a.go"}, {Path: "b.go"}})
	var sel string
	for _, l := range p.Render(40) {
		if strings.HasPrefix(StripAnsi(l), "› ") {
			sel = l
		}
	}
	if sel == "" || strings.Contains(sel, reverseSeq) || !strings.Contains(sel, openSeq(tlTheme.SelectionBand)) {
		t.Errorf("selected file row = %q", sel)
	}
}

func TestSessionStrip_FocusedChipUsesBand(t *testing.T) {
	out := chipFocused().Render("main done")
	if strings.Contains(out, reverseSeq) || !strings.Contains(out, openSeq(tlTheme.SelectionBand)) {
		t.Errorf("focused chip = %q", out)
	}
}
