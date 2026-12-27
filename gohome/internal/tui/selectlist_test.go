package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func threeItems() []SelectItem {
	return []SelectItem{
		{Value: "a", Label: "Alpha", Description: "first"},
		{Value: "b", Label: "Beta", Description: "second"},
		{Value: "c", Label: "Charlie", Description: "third"},
	}
}

func TestSelectListRenderShowsItems(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	lines := sl.Render(80)
	if len(lines) < 4 {
		t.Fatalf("expected at least 4 lines (search + 3 items), got %d", len(lines))
	}
	plain := StripAnsi(lines[1])
	if !strings.HasPrefix(plain, selMarker) {
		t.Errorf("selected item should start with '->': %q", plain)
	}
	if !strings.Contains(plain, "Alpha") {
		t.Errorf("first item should contain 'Alpha': %q", plain)
	}
	plain2 := StripAnsi(lines[2])
	if strings.HasPrefix(plain2, selMarker) {
		t.Errorf("second item should not start with '->': %q", plain2)
	}
}

func TestSelectListDescriptionByWidth(t *testing.T) {
	for _, c := range []struct {
		width int
		shown bool
	}{{80, true}, {30, false}} {
		sl := NewSelectList(threeItems(), nil)
		plain := StripAnsi(sl.Render(c.width)[1])
		if got := strings.Contains(plain, "first"); got != c.shown {
			t.Errorf("width=%d: description shown = %v, want %v: %q", c.width, got, c.shown, plain)
		}
	}
}

func TestSelectListMove(t *testing.T) {
	for _, c := range []struct {
		name  string
		start int
		key   tea.KeyPressMsg
		want  int
	}{
		{"down", 0, tea.KeyPressMsg{Code: tea.KeyDown}, 1},
		{"up from the first wraps", 0, tea.KeyPressMsg{Code: tea.KeyUp}, 2},
		{"down from the last wraps", 2, tea.KeyPressMsg{Code: tea.KeyDown}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			sl := NewSelectList(threeItems(), nil)
			sl.selected = c.start
			sl.HandleInput(c.key)
			if sl.selected != c.want {
				t.Errorf("selected = %d, want %d", sl.selected, c.want)
			}
		})
	}
}

func TestSelectListEnterCallsOnSelect(t *testing.T) {
	var got SelectItem
	sl := NewSelectList(threeItems(), nil)
	sl.onSelect = func(item SelectItem) { got = item }
	sl.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	sl.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got.Value != "b" {
		t.Errorf("onSelect got %q, want 'b'", got.Value)
	}
}

func TestSelectListEscapeCallsOnCancel(t *testing.T) {
	called := false
	sl := NewSelectList(threeItems(), nil)
	sl.onCancel = func() { called = true }
	sl.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !called {
		t.Error("onCancel should have been called")
	}
}

func TestSelectListFilterByQuery(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	sl.HandleInput(tuitest.Text("b"))
	sl.HandleInput(tuitest.Text("e"))
	if len(sl.filtered) != 1 {
		t.Fatalf("filter 'be' should match 1 item, got %d", len(sl.filtered))
	}
	if sl.filtered[0].Value != "b" {
		t.Errorf("filtered item should be Beta, got %q", sl.filtered[0].Value)
	}
}

func TestSelectListBackspaceClearsFilter(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	sl.HandleInput(tuitest.Text("z"))
	if len(sl.filtered) != 0 {
		t.Fatalf("filter 'z' should match 0 items, got %d", len(sl.filtered))
	}
	sl.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if len(sl.filtered) != 3 {
		t.Errorf("after backspace, should show all 3 items, got %d", len(sl.filtered))
	}
}

func TestSelectListScrollIndicator(t *testing.T) {
	items := make([]SelectItem, 20)
	for i := range items {
		items[i] = SelectItem{Value: string(rune('a' + i)), Label: string(rune('A' + i))}
	}
	sl := NewSelectList(items, nil)
	sl.maxVisible = 5
	lines := sl.Render(80)
	lastLine := StripAnsi(lines[len(lines)-1])
	if !strings.Contains(lastLine, "/20") {
		t.Errorf("scroll indicator should show /20: %q", lastLine)
	}
}

var ctrlD = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}

func runeKey(r rune) tea.KeyPressMsg { return tuitest.Text(string(r)) }

func TestSelectListDeleteConfirmation(t *testing.T) {
	for _, c := range []struct {
		key  tea.KeyPressMsg
		want string
	}{{runeKey('y'), "a"}, {ctrlD, "a"}, {runeKey('d'), ""}} {
		deleted := ""
		sl := NewSelectList(threeItems(), nil)
		sl.onDelete = func(item SelectItem) { deleted = item.Value }
		sl.HandleInput(ctrlD)
		if got := StripAnsi(strings.Join(sl.Render(80), "\n")); deleted != "" || !strings.Contains(got, "delete? y to confirm") {
			t.Errorf("deleted %q before the answer, want a question:\n%s", deleted, got)
		}
		sl.HandleInput(c.key)
		if deleted != c.want || sl.confirmDelete {
			t.Errorf("%s: deleted %q, want %q; still asking %v", c.key, deleted, c.want, sl.confirmDelete)
		}
	}
}

func TestSelectListDeleteDisabledWhenNoCallback(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	sl.HandleInput(ctrlD)
	if sl.confirmDelete {
		t.Errorf("asks although onDelete is nil")
	}
}

func TestSelectListDFiltersWithEmptyQuery(t *testing.T) {
	sl := NewSelectList([]SelectItem{
		{Value: "a", Label: "Alpha"},
		{Value: "d", Label: "Delta"},
	}, nil)
	sl.onDelete = func(SelectItem) {}
	sl.HandleInput(runeKey('d'))
	if sl.confirmDelete {
		t.Fatalf("'d' must not start delete")
	}
	if sl.query.buf != "d" {
		t.Fatalf("query = %q, want %q", sl.query.buf, "d")
	}
	if len(sl.filtered) != 1 || sl.filtered[0].Value != "d" {
		t.Errorf("filtered = %+v, want only Delta", sl.filtered)
	}
}

func TestSelectListBackspaceRemovesRune(t *testing.T) {
	sl := NewSelectList(threeItems(), nil)
	sl.SetQuery("caf\u00e9")
	sl.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if sl.query.buf != "caf" {
		t.Errorf("query = %q, want %q", sl.query.buf, "caf")
	}
}

func TestSelectList_WrapsLongDescriptionAtNarrowWidth(t *testing.T) {
	sl := NewSelectList([]SelectItem{
		{Value: "env", Label: "Environment variable", Description: "read from an env var at runtime"},
	}, nil)
	sl.WrapDescriptions = true
	lines := sl.Render(50)
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %q", len(lines), lines)
	}
	var descParts []string
	for _, l := range lines[1:] {
		plain := StripAnsi(l)
		if VisualWidth(plain) > 50 {
			t.Errorf("line wider than 50: %q", plain)
		}
		descParts = append(descParts, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(plain), selMarker)))
	}
	joined := strings.Join(descParts, " ")
	if !strings.Contains(joined, "read from an env var at runtime") {
		t.Errorf("full description missing: %q", joined)
	}
	first := StripAnsi(lines[1])
	col := strings.Index(first, "read")
	if col >= 0 {
		col = VisualWidth(first[:col])
	}
	cont := StripAnsi(lines[2])
	if col < 0 || !strings.HasPrefix(cont, strings.Repeat(" ", col)) || strings.TrimSpace(cont) == "" {
		t.Errorf("continuation not aligned to description column %d: %q", col, cont)
	}
}

func TestSelectList_NoWrapByDefault(t *testing.T) {
	var items []SelectItem
	for i := 0; i < 12; i++ {
		items = append(items, SelectItem{
			Value:       fmt.Sprintf("v%d", i),
			Label:       strings.Repeat("l", 40),
			Description: "a fairly long description that would wrap at narrow widths",
		})
	}
	sl := NewSelectList(items, nil)
	wide := len(sl.Render(80))
	narrow := len(sl.Render(50))
	if narrow != wide {
		t.Errorf("lines at width 50 = %d, at width 80 = %d; want equal (no wrapping)", narrow, wide)
	}
}
