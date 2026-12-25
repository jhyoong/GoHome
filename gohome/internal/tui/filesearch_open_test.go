package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/clipboard"
)

var (
	ctrlP = tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	ctrlN = tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
)

func popupModel(t *testing.T, text, query string) *Model {
	t.Helper()
	m := sizedModel(80, 24)
	openPopup(t, m, text, query)
	return m
}

func openPopup(t *testing.T, m *Model, text, query string) {
	t.Helper()
	typeRunes(m, text)
	m.Update(FileSearchResultMsg{Query: query, Results: []ScoredResult{{Path: "tui/model.go"}}})
	if !m.fileSearchOpen() {
		t.Fatalf("setup: popup not open for %q", query)
	}
}

func requireNoPopup(t *testing.T, m *Model) {
	t.Helper()
	if m.fileSearching || m.fileSearch.visible || m.fileSearch.query != "" {
		t.Errorf("popup state left: searching %v, visible %v, query %q", m.fileSearching, m.fileSearch.visible, m.fileSearch.query)
	}
}

func TestRecalledPromptIsNotCutByThePopup(t *testing.T) {
	const recalled = "ask @bob about the parser and the tests"
	m := sizedModel(80, 24)
	m.editor.AddHistory(recalled)
	openPopup(t, m, "@mod", "mod")

	pressKey(m, ctrlP)
	requireNoPopup(t, m)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	if got := m.editor.Value(); got != recalled {
		t.Errorf("after Tab: %q, want %q", got, recalled)
	}

	pressKey(m, ctrlN)
	if got := m.editor.Value(); got != "@mod" {
		t.Errorf("draft = %q", got)
	}
	requireNoPopup(t, m)
}

func TestPopupClosesWhenTheTextChanges(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(m *Model)
	}{
		{"recalled prompt with the same query", func(m *Model) {
			m.editor.AddHistory("ask @mod")
			pressKey(m, ctrlP)
		}},
		{"alt+enter", func(m *Model) { pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}) }},
		{"clipboard paste", func(m *Model) { m.Update(clipboardPasteMsg{paths: []string{"/tmp/a.png"}}) }},
		{"paste", func(m *Model) { paste(m, " and more") }},
		{"external editor", func(m *Model) { m.Update(ExternalEditorMsg{Content: "ask @bob about it"}) }},
		{"space", func(m *Model) { typeRunes(m, " ") }},
		{"ctrl+u", func(m *Model) { pressKey(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := popupModel(t, "see @mod", "mod")
			tt.change(m)
			requireNoPopup(t, m)
			before := m.editor.Value()
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
			if got := m.editor.Value(); got != before {
				t.Errorf("Tab changed %q to %q", before, got)
			}
		})
	}
}

func TestOnlyTypingOpensThePopup(t *testing.T) {
	const text = "look at @main.go"
	for _, tt := range []struct {
		name   string
		change func(t *testing.T) *Model
	}{
		{"ctrl+p", func(*testing.T) *Model {
			m := sizedModel(80, 24)
			m.editor.AddHistory(text)
			pressKey(m, ctrlP)
			return m
		}},
		{"up while browsing", func(*testing.T) *Model {
			m := sizedModel(80, 24)
			m.editor.AddHistory(text)
			m.editor.AddHistory("newer")
			pressKey(m, ctrlP)
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
			return m
		}},
		{"external editor", func(*testing.T) *Model {
			m := sizedModel(80, 24)
			m.Update(ExternalEditorMsg{Content: text})
			return m
		}},
		{"queued message pulled back", func(t *testing.T) *Model {
			m := startRun(t)
			m.pendingMessages = []string{text}
			pressKey(m, escKey)
			return m
		}},
		{"unread message at the end of a run", func(t *testing.T) *Model {
			m := startRun(t)
			m.mainSession().PendingSteer = text
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
			return m
		}},
		{"message of a cancelled run", func(t *testing.T) *Model {
			m := startRun(t)
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRewound, SessionID: "main", RewoundText: text}})
			return m
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.change(t)
			if got := m.editor.Value(); got != text {
				t.Fatalf("setup: editor holds %q", got)
			}
			requireNoPopup(t, m)

			pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
			requireNoPopup(t, m)
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyHome})
			typeRunes(m, "x")
			requireNoPopup(t, m)

			pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnd})
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
			if m.fileSearch.query != "main.g" {
				t.Errorf("query = %q after an edit of the word", m.fileSearch.query)
			}
		})
	}
}

func TestPopupStaysForItsQuery(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(m *Model)
		want   string
	}{
		{"text typed before it", func(m *Model) {
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyHome})
			typeRunes(m, "x")
		}, "xsee @tui/model.go "},
		{"message put back before it", func(m *Model) {
			m.mainSession().PendingSteer = "ask @bob first"
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
		}, "ask @bob first\nsee @tui/model.go "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := startRun(t)
			openPopup(t, m, "see @mod", "mod")
			tt.change(m)
			if !m.fileSearchOpen() {
				t.Fatal("popup closed")
			}
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
			if got := m.editor.Value(); got != tt.want {
				t.Errorf("editor = %q, want %q", got, tt.want)
			}
			requireNoPopup(t, m)
		})
	}
}

func TestDismissedPopupStaysClosed(t *testing.T) {
	m := popupModel(t, "see @mod", "mod")
	pressKey(m, escKey)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	requireNoPopup(t, m)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	typeRunes(m, "e")
	if m.fileSearch.query != "mode" {
		t.Errorf("query = %q, want mode", m.fileSearch.query)
	}
}

func TestClipboardErrorKeepsThePopup(t *testing.T) {
	m := popupModel(t, "see @mod", "mod")
	m.Update(clipboardPasteMsg{err: clipboard.ErrEmpty})
	if !m.fileSearchOpen() {
		t.Error("popup closed, but the text did not change")
	}
}

func TestAtQuery(t *testing.T) {
	for _, tt := range []struct {
		text, query string
		ok          bool
	}{
		{"@mod", "mod", true},
		{"see @mod", "mod", true},
		{"see\n@mod", "mod", true},
		{"@internal/tui", "internal/tui", true},
		{"@node_modules/@types/no", "node_modules/@types/no", true},
		{"mail bob@example.com", "", false},
		{"@", "", false},
		{"@mod ", "", false},
		{"@mod x", "", false},
		{"", "", false},
	} {
		if q, ok := atQuery(tt.text); q != tt.query || ok != tt.ok {
			t.Errorf("atQuery(%q) = %q, %v, want %q, %v", tt.text, q, ok, tt.query, tt.ok)
		}
	}
}

func TestChosenPathIsInsertedWhole(t *testing.T) {
	for _, tt := range []struct{ query, path string }{
		{"my", "my docs/a b.md"},
		{"node_modules/@ty", "node_modules/@types/node/fs.d.ts"},
		{"b.go", "a @b.go"},
		{`internal\tui`, `gohome\internal\tui.go`},
	} {
		m := sizedModel(80, 24)
		typeRunes(m, "read @"+tt.query)
		m.Update(FileSearchResultMsg{Query: tt.query, Results: []ScoredResult{{Path: tt.path}}})
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if got, want := m.editor.Value(), "read @"+tt.path+" "; got != want {
			t.Errorf("editor = %q, want %q", got, want)
		}
		requireNoPopup(t, m)
	}
}

func TestRowOfAnOlderQueryIsNotTaken(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyTab}} {
		stale := func() *Model {
			m := popupModel(t, "see @mod", "mod")
			typeRunes(m, "ern_parser")
			pressKey(m, key)
			if got := m.editor.Value(); got != "see @modern_parser" {
				t.Fatalf("%v: editor = %q", key, got)
			}
			if !m.fileSearchOpen() || m.runActive() {
				t.Fatalf("%v: popup open %v, run active %v", key, m.fileSearchOpen(), m.runActive())
			}
			return m
		}

		m := stale()
		m.Update(FileSearchResultMsg{Query: "modern_parser", Results: []ScoredResult{{Path: "src/modern_parser.go"}}})
		pressKey(m, key)
		if got, want := m.editor.Value(), "see @src/modern_parser.go "; got != want {
			t.Errorf("%v: editor = %q, want %q", key, got, want)
		}

		m = stale()
		m.Update(FileSearchResultMsg{Query: "modern_parser"})
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.editor.Value() != "" || !m.runActive() {
			t.Errorf("%v: Enter after a search with no result did not send: %q", key, m.editor.Value())
		}
	}
}

func TestRowThatStillMatchesIsTaken(t *testing.T) {
	m := popupModel(t, "see @mod", "mod")
	typeRunes(m, "el")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got, want := m.editor.Value(), "see @tui/model.go "; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
}

func TestNewSearchStopsTheOldOne(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	start := func(m *Model) tea.Cmd {
		_, cmd := m.Update(fileSearchDebounceMsg{query: m.fileSearch.query})
		if cmd == nil {
			t.Fatal("no search started")
		}
		return cmd
	}

	m := sizedModel(80, 24)
	typeRunes(m, "@mo")
	old := start(m)
	typeRunes(m, "d")
	current := start(m)
	if msg := old(); msg != nil {
		t.Errorf("the old search returned %v", msg)
	}
	if _, ok := current().(FileSearchResultMsg); !ok {
		t.Error("the current search returned no result")
	}

	typeRunes(m, "e")
	closed := start(m)
	typeRunes(m, " ")
	if msg := closed(); msg != nil {
		t.Errorf("a search after the popup closed returned %v", msg)
	}
}
