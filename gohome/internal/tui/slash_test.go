package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestSlashYoloCallbackFires(t *testing.T) {
	m := tui.New(nil, "")

	var recorded []bool
	m.SetSlashCallbacks(tui.SlashCallbacks{Yolo: func(v bool) { recorded = append(recorded, v) }})
	m = apply(m, tea.WindowSizeMsg{Width: 80, Height: 24})

	m = typeAndEnter(m, "/yolo")
	requireView(t, m, "YOLO mode ON")

	m = typeAndEnter(m, "/yolo")
	requireView(t, m, "YOLO mode OFF")

	if len(recorded) < 2 {
		t.Fatalf("callback called %d times, want at least 2; recorded: %v", len(recorded), recorded)
	}
	if recorded[0] != true {
		t.Errorf("first callback value: got %v, want true", recorded[0])
	}
	if recorded[1] != false {
		t.Errorf("second callback value: got %v, want false", recorded[1])
	}
}

func TestSlashNewNotConfigured(t *testing.T) {
	m := typeAndEnter(newSized(), "/new")
	requireView(t, m, "not configured")
}

func TestTabCompletesSlashCommand(t *testing.T) {
	for typed, want := range map[string]string{
		"/": "/auto ", "/mo": "/model ", "/xyz": "/xyz", "/model ": "/model ",
	} {
		m := typeKeys(newSized(), typed)
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyTab})
		if got := m.EditorValue(); got != want {
			t.Errorf("%q: editor = %q, want %q", typed, got, want)
		}
	}
	requireNoView(t, typeKeys(newSized(), "/xyz"), "/auto")
}

func TestSlashPaletteHighlightsFirstMatch(t *testing.T) {
	m := newSized()

	m = typeKeys(m, "/re")

	for _, line := range strings.Split(tuitest.NoColor(m.View().Content), "\n") {
		if strings.Contains(line, "/resume") {
			if !strings.Contains(line, "\x1b[1m") {
				t.Errorf("/resume is not bold: %q", line)
			}
			return
		}
	}
	t.Fatal("palette lacks /resume")
}

func TestSlashModelNoConfigs(t *testing.T) {
	m := typeAndEnter(newSized(), "/model")
	requireView(t, m, "Current model:")
}

func TestSlashMouseTogglesMouseTracking(t *testing.T) {
	m := tui.New(nil, "")

	if !m.MouseEnabled() {
		t.Fatal("mouseEnabled should be true initially")
	}
	m = apply(m, tea.WindowSizeMsg{Width: 80, Height: 24})

	m = typeAndEnter(m, "/mouse")
	requireView(t, m, "Mouse tracking OFF")
	if mode := m.View().MouseMode; mode != tea.MouseModeNone {
		t.Errorf("mouse mode after OFF = %v, want none", mode)
	}

	m = typeAndEnter(m, "/mouse")
	requireView(t, m, "Mouse tracking ON")
	if mode := m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Errorf("mouse mode after ON = %v, want cell motion", mode)
	}
}

func TestSlashModelCallsCallback(t *testing.T) {
	m := tui.New(nil, "")
	m.SetSettings(config.Settings{
		ModelConfig: map[string]config.ModelConfig{
			"ep1": {ModelName: "model-a"},
			"ep2": {ModelName: "model-b"},
		},
		DefaultModel: "ep1",
	})

	var calledWith string
	m.SetSlashCallbacks(tui.SlashCallbacks{
		SetModel: func(name string) (string, int, error) {
			calledWith = name
			return "model-b", 200000, nil
		},
	})

	m = typeAndEnter(apply(m, tea.WindowSizeMsg{Width: 80, Height: 24}), "/model")
	requireView(t, m, "ep1")
	requireView(t, m, "ep2")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "Model set to")

	if calledWith == "" {
		t.Error("SetModel callback was not called")
	}
}

func TestSlashModelWithName(t *testing.T) {
	m := tui.New(nil, "")
	var calledWith string
	m.SetSlashCallbacks(tui.SlashCallbacks{
		SetModel: func(name string) (string, int, error) {
			calledWith = name
			return "model-b", 200000, nil
		},
	})
	m = typeAndEnter(apply(m, tea.WindowSizeMsg{Width: 80, Height: 24}), "/model ep2")
	if calledWith != "ep2" {
		t.Errorf("SetModel called with %q, want ep2", calledWith)
	}
	requireView(t, m, "Model set to ep2")
	requireView(t, m, "model-b")
}

func TestSlashModelWithUnknownName(t *testing.T) {
	m := tui.New(nil, "")
	m.SetSlashCallbacks(tui.SlashCallbacks{
		SetModel: func(name string) (string, int, error) {
			return "", 0, fmt.Errorf("unknown model %q", name)
		},
	})
	m = typeAndEnter(apply(m, tea.WindowSizeMsg{Width: 80, Height: 24}), "/model nope")
	requireView(t, m, `/model: unknown model "nope"`)
}

func TestSlashClearQueue(t *testing.T) {
	m := tui.New(nil, "")
	m.SetPendingMessages([]string{"a", "b", "c"})
	m = typeAndEnter(apply(m, tea.WindowSizeMsg{Width: 80, Height: 24}), "/clear-queue")
	requireView(t, m, "Cleared 3 queued message(s)")
}

func resumeAndDelete(t *testing.T, mainID string, listings []session.Listing) *tui.Model {
	t.Helper()
	m := tui.New(nil, mainID)
	m = apply(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) { return listings, nil },
	})
	m = apply(m, tuitest.Text("/resume"))
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = apply(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = apply(m, tuitest.Text("y"))
	return m
}

func TestResumeDeleteRefusesActiveSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cur.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := resumeAndDelete(t, "cur", []session.Listing{{ID: "cur", Title: "current", Path: path}})
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("active session file was removed: %v", err)
	}
	if !strings.Contains(m.StatusMsg(), "active session") {
		t.Errorf("status = %q, want refusal message", m.StatusMsg())
	}
}

func TestResumeDeleteShowsRemoveError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.jsonl")
	m := resumeAndDelete(t, "cur", []session.Listing{{ID: "old", Title: "old", Path: path}})
	if strings.Contains(m.StatusMsg(), "Deleted") {
		t.Errorf("status = %q, should not report success", m.StatusMsg())
	}
	if !strings.Contains(m.StatusMsg(), "old") || !strings.Contains(m.StatusMsg(), "delete") {
		t.Errorf("status = %q, want delete error for old", m.StatusMsg())
	}
}
