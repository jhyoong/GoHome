package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func sampleListings() []session.Listing {
	now := time.Now()
	return []session.Listing{
		{
			ID:         "abc123",
			Title:      "fix the login bug",
			StartedAt:  now.Add(-2 * time.Hour),
			LastActive: now.Add(-1 * time.Hour),
			Path:       "/tmp/test-abc123.jsonl",
		},
		{
			ID:         "def456",
			Title:      "",
			StartedAt:  now.Add(-48 * time.Hour),
			LastActive: now.Add(-24 * time.Hour),
			Path:       "/tmp/test-def456.jsonl",
		},
		{
			ID:         "ghi789",
			Title:      "refactor the TUI renderer",
			StartedAt:  now.Add(-168 * time.Hour),
			LastActive: now.Add(-72 * time.Hour),
			Path:       "/tmp/test-ghi789.jsonl",
		},
	}
}

func TestSessionBrowserRender(t *testing.T) {
	sb := NewSessionBrowser(sampleListings())
	lines := sb.Render(80)
	if len(lines) < 4 {
		t.Fatalf("expected at least 4 lines (search + 3 items), got %d", len(lines))
	}
	joined := strings.Join(lines, "\n")
	plainJoined := StripAnsi(joined)
	if !strings.Contains(plainJoined, "fix the login bug") {
		t.Error("should show session title")
	}
}

func TestSessionBrowserUsesIDWhenNoTitle(t *testing.T) {
	sb := NewSessionBrowser(sampleListings())
	lines := sb.Render(80)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "def456") {
		t.Error("should fall back to session ID when title is empty")
	}
}

func TestSessionBrowserSelectReturnsListing(t *testing.T) {
	var selected session.Listing
	listings := sampleListings()
	sb := NewSessionBrowser(listings)
	sb.SetOnSelect(func(l session.Listing) { selected = l })
	sb.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	sb.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if selected.ID != "def456" || selected.Path != listings[1].Path {
		t.Errorf("selected %+v, want def456 with path %q", selected, listings[1].Path)
	}
}

func TestSessionBrowserCancel(t *testing.T) {
	cancelled := false
	sb := NewSessionBrowser(sampleListings())
	sb.SetOnCancel(func() { cancelled = true })
	sb.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !cancelled {
		t.Error("Escape should call onCancel")
	}
}

func TestSessionBrowserRelativeTime(t *testing.T) {
	sb := NewSessionBrowser(sampleListings())
	lines := sb.Render(80)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "ago") {
		t.Errorf("should show relative time: %s", joined)
	}
}

func TestSessionBrowserSetQuery(t *testing.T) {
	sb := NewSessionBrowser(sampleListings())
	sb.SetQuery("login")
	lines := sb.Render(80)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "fix the login bug") {
		t.Error("filtered list should contain 'fix the login bug'")
	}
	if strings.Contains(joined, "refactor the TUI") {
		t.Error("filtered list should not contain 'refactor the TUI'")
	}
}

func TestRelativeTime(t *testing.T) {
	tests := []struct {
		dur    time.Duration
		expect string
	}{
		{30 * time.Second, "just now"},
		{5 * time.Minute, "5m ago"},
		{2 * time.Hour, "2h ago"},
		{48 * time.Hour, "2d ago"},
		{14 * 24 * time.Hour, "2w ago"},
	}
	now := time.Now()
	for _, tt := range tests {
		got := relativeTime(now.Add(-tt.dur))
		if got != tt.expect {
			t.Errorf("relativeTime(%v) = %q, want %q", tt.dur, got, tt.expect)
		}
	}
}

func TestSessionBrowserDeleteKeepsItemOnFailure(t *testing.T) {
	sb := NewSessionBrowser(sampleListings())
	sb.SetOnDelete(func(session.Listing) bool { return false })
	sb.HandleInput(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	sb.HandleInput(tuitest.Text("y"))
	if len(sb.listings) != len(sampleListings()) {
		t.Errorf("listings = %d, want %d", len(sb.listings), len(sampleListings()))
	}
}

func TestSessionBrowserDeleteRemovesItemOnSuccess(t *testing.T) {
	var got string
	sb := NewSessionBrowser(sampleListings())
	sb.SetOnDelete(func(l session.Listing) bool { got = l.ID; return true })
	sb.HandleInput(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	sb.HandleInput(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	first := sampleListings()[0].ID
	if got != first {
		t.Fatalf("deleted %q, want %q", got, first)
	}
	for _, l := range sb.listings {
		if l.ID == first {
			t.Errorf("deleted listing %q still shown", first)
		}
	}
}

func TestListingToItem_SanitizesTitle(t *testing.T) {
	item := listingToItem(session.Listing{ID: "abc123", Title: "fix\x1b]52;c;aGk=\x07 \x1b[2Jbug"})
	if item.Label != "fix bug" {
		t.Errorf("Label = %q, want %q", item.Label, "fix bug")
	}
	if item.Value != "abc123" {
		t.Errorf("Value = %q, want %q", item.Value, "abc123")
	}
}

func TestSessionBrowserKeepsFullAgeAtNarrowWidth(t *testing.T) {
	listings := []session.Listing{{
		ID:         "long01",
		Title:      strings.Repeat("a", 40),
		LastActive: time.Now(),
	}}
	sb := NewSessionBrowser(listings)
	lines := sb.Render(50)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "just now") {
		t.Errorf("age should show in full, got:\n%s", joined)
	}
	for _, line := range lines {
		if w := VisualWidth(line); w > 50 {
			t.Errorf("line is %d columns wide, want <= 50: %q", w, StripAnsi(line))
		}
	}
}

func TestDeleteConfirmFitsWidth(t *testing.T) {
	listings := []session.Listing{{ID: "long01", Title: strings.Repeat("a", 40), LastActive: time.Now()}}
	sb := NewSessionBrowser(listings)
	sb.SetOnDelete(func(session.Listing) bool { return false })
	sb.HandleInput(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	lines := sb.Render(50)
	if !strings.Contains(StripAnsi(strings.Join(lines, "\n")), "delete?") {
		t.Fatalf("no confirm line:\n%s", strings.Join(lines, "\n"))
	}
	for _, line := range lines {
		if w := VisualWidth(line); w > 50 {
			t.Errorf("line width %d > 50: %q", w, StripAnsi(line))
		}
	}
}

func TestSessionBrowserTitleOneRow(t *testing.T) {
	l := session.Listing{ID: "x", Title: "first line\nsecond line\n\tthird line that is long enough to cut"}
	item := listingToItem(l)
	if strings.ContainsAny(item.Label, "\n\r\t") || VisualWidth(item.Label) > 40 {
		t.Errorf("label = %q", item.Label)
	}
}
