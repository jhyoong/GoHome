package tui

import (
	"fmt"
	"strings"
	"testing"
)

func panelLines(p panel, width, maxHeight int) []string {
	return strings.Split(StripAnsi(p.render(width, maxHeight)), "\n")
}

func numbered(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("  row %02d", i+1)
	}
	return lines
}

func TestPanelWidth(t *testing.T) {
	p := panel{
		title:    "Allow this shell command, which has a very long title?",
		source:   "◐ " + strings.Repeat("task ", 30),
		status:   "+1 waiting",
		sections: []panelSection{{lines: []string{"  " + strings.Repeat("wide", 80)}}, {lines: numbered(3)}},
		keys:     []panelKey{{"arrows choose", 2}, {"Enter confirm", 1}, {"Esc deny and stop", 0}},
	}
	for _, w := range []int{20, 44, 80, 200} {
		for i, l := range panelLines(p, w, 0) {
			if got := VisualWidth(l); got != w {
				t.Errorf("width %d, line %d is %d columns: %q", w, i, got, l)
			}
		}
	}
}

func TestPanelCutsSourceFirst(t *testing.T) {
	p := panel{title: "Allow this shell command?", source: strings.Repeat("s", 60), status: "+1 waiting"}
	top := panelLines(p, 60, 0)[0]
	if !strings.HasPrefix(top, "━━ Allow this shell command? ━") {
		t.Errorf("title was cut: %q", top)
	}
	if !strings.HasSuffix(top, "s… · +1 waiting ━━") {
		t.Errorf("want the source cut and the status whole: %q", top)
	}
	p.source, p.status = strings.Repeat("s", 60), ""
	if top = panelLines(p, 44, 0)[0]; !strings.HasSuffix(top, "s… ━━") {
		t.Errorf("want the source cut: %q", top)
	}
}

func TestPanelDropsBlankLinesFirst(t *testing.T) {
	p := panel{title: "T", sections: []panelSection{{lines: numbered(2)}, {lines: []string{"  a", "  b"}}}, keys: []panelKey{{"Esc back", 0}}}
	full := panelLines(p, 40, 0)
	if want := 1 + 2 + 1 + 2 + 1 + 1; len(full) != want {
		t.Fatalf("%d lines, want %d:\n%s", len(full), want, strings.Join(full, "\n"))
	}
	got := panelLines(p, 40, len(full)-1)
	for _, l := range got {
		if strings.TrimSpace(l) == "" {
			t.Errorf("a blank line is left:\n%s", strings.Join(got, "\n"))
		}
	}
	for _, want := range []string{"row 01", "row 02", "  a", "  b", "Esc back"} {
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("%q is missing", want)
		}
	}
}

func TestPanelUsesShort(t *testing.T) {
	p := panel{title: "T", sections: []panelSection{
		{lines: numbered(20), scroll: &scrollState{}, short: []string{"  v shows the diff"}},
		{lines: []string{"  option"}},
	}, keys: []panelKey{{"Esc back", 0}}}
	got := panelLines(p, 40, 5) // title, 2 for the section, option, keys
	out := strings.Join(got, "\n")
	if strings.Contains(out, "row") || !strings.Contains(out, "v shows the diff") || !strings.Contains(out, "option") {
		t.Errorf("want the short form:\n%s", out)
	}
}

func TestPanelScrollWindow(t *testing.T) {
	s := &scrollState{}
	p := panel{title: "T", sections: []panelSection{{lines: numbered(20), scroll: s, hint: "v show less"}}, keys: []panelKey{{"Esc back", 0}}}
	out := strings.Join(panelLines(p, 60, 8), "\n") // title, 6, keys
	for _, want := range []string{"row 01", "row 05", "lines 1-5 of 20 · PgUp/PgDn scroll · v show less"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "row 06") {
		t.Errorf("row 06 should not fit:\n%s", out)
	}
	if s.max != 15 || s.win != 5 {
		t.Errorf("scroll = %+v, want max 15 and win 5", *s)
	}
	s.pos = 99
	if out = strings.Join(panelLines(p, 60, 8), "\n"); !strings.Contains(out, "row 20") || s.pos != 15 {
		t.Errorf("pos = %d, want 15 at the end:\n%s", s.pos, out)
	}
	panelLines(p, 60, 0)
	if s.max != 0 {
		t.Errorf("max = %d when everything fits, want 0", s.max)
	}
}

func TestPanelScrollFollowsMark(t *testing.T) {
	s := &scrollState{}
	p := panel{title: "T", sections: []panelSection{{lines: numbered(20), scroll: s, follow: true, mark: [2]int{11, 13}}}, keys: []panelKey{{"Esc back", 0}}}
	if out := strings.Join(panelLines(p, 60, 8), "\n"); !strings.Contains(out, "row 12") || !strings.Contains(out, "row 13") {
		t.Errorf("the marked rows are not in view:\n%s", out)
	}
}

func TestPanelKeysKeepEsc(t *testing.T) {
	p := panel{title: "T", keys: []panelKey{{"arrows choose", 3}, {"Enter confirm", 1}, {"e edit rule", 2}, {"Esc deny and stop", 0}}}
	lines := panelLines(p, 44, 0)
	last := lines[len(lines)-1]
	if !strings.Contains(last, "Enter confirm · Esc deny and stop") || strings.Contains(last, "arrows") || strings.Contains(last, "edit rule") {
		t.Errorf("key line = %q", last)
	}
	lines = panelLines(p, 24, 0)
	if last = lines[len(lines)-1]; strings.TrimSpace(last) != "Esc deny and stop" {
		t.Errorf("key line = %q", last)
	}
}

// A window too low for even the options keeps the end of the panel.
func TestPanelTinyHeight(t *testing.T) {
	p := panel{title: "T", sections: []panelSection{{lines: numbered(9)}}, keys: []panelKey{{"Esc back", 0}}}
	for h := 1; h < 6; h++ {
		got := panelLines(p, 40, h)
		if len(got) != h || !strings.Contains(got[len(got)-1], "Esc back") {
			t.Errorf("height %d: %d lines:\n%s", h, len(got), strings.Join(got, "\n"))
		}
	}
}
