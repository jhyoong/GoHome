package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
)

const draftText = "my draft @pars"

func completedViewWithDraft(t *testing.T) *Model {
	t.Helper()
	m := sizedModel(80, 24)
	addChild(m, "c1", "task", false, "done")
	child := m.sessions["c1"]
	child.Completed = true
	child.Timeline = []TimelineEntry{
		{Kind: KindUser, Text: "task"},
		{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: "a\nb", Status: "success"},
		{Kind: KindAssistant, Text: "answer"},
	}
	typeRunes(m, draftText)
	m.Update(FileSearchResultMsg{Query: "pars", Results: []ScoredResult{{Path: "parser.go"}, {Path: "parser_test.go"}}})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	if m.focused != "c1" {
		t.Fatalf("focused = %q, want c1", m.focused)
	}
	return m
}

func TestCompletedViewKeysActOnTheTimeline(t *testing.T) {
	m := completedViewWithDraft(t)
	requireNotInView(t, m, "parser_test.go")
	pressKey(m, upKey)
	if m.cursor != 1 || m.chat.cursor != 1 {
		t.Fatalf("after Up: cursor = %d, drawn at %d, want 1", m.cursor, m.chat.cursor)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.sessions["c1"].Timeline[1].Expanded {
		t.Error("Enter did not expand the entry")
	}
	pressKey(m, downKey)
	if m.cursor != 2 {
		t.Errorf("after Down: cursor = %d, want 2", m.cursor)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" || m.editor.Value() != draftText {
		t.Errorf("after Left: focused %q, draft %q", m.focused, m.editor.Value())
	}
}

func TestCompletedViewPagesWithADraft(t *testing.T) {
	m := completedViewWithDraft(t)
	for range 40 {
		m.AddTimelineEntry("c1", TimelineEntry{Kind: KindNotice, Text: "line"})
	}
	m.AddTimelineEntry("c1", TimelineEntry{Kind: KindNotice, Text: "last line"})
	requireView(t, m, "last line")
	pressKey(m, pgUpKey)
	requireNotInView(t, m, "last line")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	requireView(t, m, "last line")
}

func TestCompletedViewEscKeepsTheFileSearch(t *testing.T) {
	m := completedViewWithDraft(t)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	requireView(t, m, draftText, "parser_test.go")
}

func TestCompletedViewKeepsTheDraft(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	for name, msg := range map[string]tea.Msg{
		"text":        tea.KeyPressMsg{Code: 'x', Text: "x"},
		"backspace":   tea.KeyPressMsg{Code: tea.KeyBackspace},
		"enter":       tea.KeyPressMsg{Code: tea.KeyEnter},
		"shift+enter": tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift},
		"tab":         tea.KeyPressMsg{Code: tea.KeyTab},
		"esc":         tea.KeyPressMsg{Code: tea.KeyEscape},
		"ctrl+c":      ctrlCKey,
		"pgup":        pgUpKey,
		"pgdown":      tea.KeyPressMsg{Code: tea.KeyPgDown},
		"ctrl+p":      ctrl('p'),
		"ctrl+n":      ctrl('n'),
		"ctrl+g":      ctrl('g'),
		"ctrl+v":      ctrl('v'),
		"paste":       tea.PasteMsg{Content: "pasted"},
		"empty paste": tea.PasteMsg{},
	} {
		t.Run(name, func(t *testing.T) {
			m := completedViewWithDraft(t)
			m.editor.AddHistory("older prompt")
			m.SetClipboardReader(func(context.Context) (clip.Content, error) {
				t.Error("the clipboard was read")
				return clip.Content{}, nil
			})
			if cmd := update(m, msg); cmd != nil && name != "ctrl+c" {
				t.Errorf("started a command: %T", cmd())
			}
			if got := m.editor.Value(); got != draftText {
				t.Errorf("draft = %q, want %q", got, draftText)
			}
		})
	}
}
