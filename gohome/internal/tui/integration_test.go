package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

// requireNoView fails when the rendered view, as plain text, has unwanted.
func requireNoView(t *testing.T, m *tui.Model, unwanted string) {
	t.Helper()
	if view := plainView(m); strings.Contains(view, unwanted) {
		t.Fatalf("view has %q:\n%s", unwanted, view)
	}
}

func TestSlashResumeOpensAndCloses(t *testing.T) {
	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session"}}, nil
		},
	})

	m = typeAndEnter(m, "/resume")
	requireView(t, m, "test session")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	requireNoView(t, m, "test session")
}

func TestSlashResumeWithFilterPreFills(t *testing.T) {
	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{
				{ID: "s1", Title: "fix login bug"},
				{ID: "s2", Title: "refactor renderer"},
			}, nil
		},
	})

	m = typeAndEnter(m, "/resume login")
	requireView(t, m, "fix login bug")
	requireNoView(t, m, "refactor renderer")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	requireNoView(t, m, "fix login bug")
}

func TestSlashResumeLoadsHistory(t *testing.T) {
	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session"}}, nil
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			id := l.ID
			s := session.NewSession(id, "/tmp", "m", "e")
			s.History = []common.Message{
				{Role: common.RoleUser, Content: []common.Block{
					{Kind: common.BlockText, Text: "previous question"},
				}},
				{Role: common.RoleAssistant, Content: []common.Block{
					{Kind: common.BlockText, Text: "previous answer"},
				}},
			}
			return s, nil, nil
		},
	})

	m = typeAndEnter(m, "/resume")
	requireView(t, m, "test session")

	// Select the session (Enter on the first item).
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "previous question")
	requireView(t, m, "previous answer")
}

func TestSlashResumeDeleteRemovesImageFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s1.jsonl")
	imgDir := session.ImageDirFor(path)
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}

	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session", Path: path}}, nil
		},
	})
	m = typeAndEnter(m, "/resume")
	// Ctrl+D asks, the second Ctrl+D confirms.
	m = apply(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	_ = apply(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("session file still exists: %v", err)
	}
	if _, err := os.Stat(imgDir); !os.IsNotExist(err) {
		t.Errorf("image folder still exists: %v", err)
	}
}

// Ctrl+D on a session that another gohome process has open deletes nothing,
// also when the list does not mark it as open.
func TestSlashResumeDeleteRefusesOpenSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := session.TryLock(path, session.LockInfo{PID: 1, Mode: session.LockForeground})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })

	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session", Path: path}}, nil
		},
	})
	m = typeAndEnter(m, "/resume")
	m = apply(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = apply(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

	requireView(t, m, "Cannot delete s1: it is open in another gohome process")
	requireView(t, m, "test session")
	if _, err := os.Stat(path); err != nil {
		t.Errorf("session file was removed: %v", err)
	}
}

func TestSlashResumeShowsRefusal(t *testing.T) {
	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session", Live: true}}, nil
		},
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			return nil, nil, errors.New("session s1 is open in another gohome process (pid 7)")
		},
	})
	m = typeAndEnter(m, "/resume")
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "/resume: session s1 is open in another gohome process (pid 7)")
}

// The end of the message says what to do, so it must not be cut off.
func TestSlashResumeRefusalWraps(t *testing.T) {
	const msg = "session abcd2345 is open in another gohome process (pid 48213, running in the background); watch it with: gohome --session abcd2345"
	m := newSized()
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "abcd2345", Title: "test session", Live: true}}, nil
		},
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			return nil, nil, errors.New(msg)
		},
	})
	m = typeAndEnter(m, "/resume")
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	view := tui.StripAnsi(m.View().Content)
	if !strings.Contains(strings.Join(strings.Fields(view), " "), "/resume: "+msg) {
		t.Errorf("the message is not complete:\n%s", view)
	}
	lines := strings.Split(view, "\n")
	if len(lines) > snapshotH {
		t.Errorf("the frame has %d lines, want at most %d", len(lines), snapshotH)
	}
	for _, l := range lines {
		if w := tui.VisualWidth(l); w > snapshotW {
			t.Errorf("line of %d columns: %q", w, l)
		}
	}
}

func TestStatusMsgClearedOnSend(t *testing.T) {
	fe := tui.NewFrontend()
	m := newModel(fe)
	m = apply(m, tea.WindowSizeMsg{Width: snapshotW, Height: snapshotH})
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "s1", Title: "test session"}}, nil
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			id := l.ID
			return session.NewSession(id, "/tmp", "m", "e"), nil, nil
		},
	})

	// Drain input channel so sends don't block.
	go func() {
		for range fe.InputCh() {
		}
	}()

	m = typeAndEnter(m, "/resume")
	requireView(t, m, "test session")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "Resumed:")

	m = typeAndEnter(m, "hello")
	requireView(t, m, "hello")
	requireNoView(t, m, "Resumed:")
}

func TestSlashModelOpensSelector(t *testing.T) {
	m := newSized()
	m.SetSettings(config.Settings{
		ModelConfig: map[string]config.ModelConfig{
			"anthropic": {ModelName: "claude-sonnet-4-20250514"},
			"openai":    {ModelName: "gpt-4o"},
		},
		DefaultModel: "anthropic",
	})

	m = typeAndEnter(m, "/model")
	requireView(t, m, "anthropic")
	requireView(t, m, "openai")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	requireNoView(t, m, "gpt-4o")
}
