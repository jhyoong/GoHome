package tui

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

var ctrlYKey = tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl}

func copyModel(write func(context.Context, string) error) *Model {
	m := sizedModel(80, 24)
	m.SetClipboardWriter(write)
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser, Text: "hello"})
	m.AddTimelineEntry("main", TimelineEntry{
		Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: "file.go", Status: "success",
	})
	pressKey(m, downKey)
	return m
}

func TestCopyKeyCopiesTheSelectedEntry(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, "Copied to clipboard"},
		{errors.New("no tool"), "Copy failed: no tool"},
	} {
		var copied []string
		m := copyModel(func(_ context.Context, s string) error { copied = append(copied, s); return c.err })
		cmd := update(m, ctrlYKey)
		if len(copied) != 0 || cmd == nil {
			t.Fatalf("Update wrote %q itself, want a command", copied)
		}
		if again := update(m, ctrlYKey); again != nil {
			t.Error("a second press started another copy")
		}
		m.Update(cmd())
		if want := "[tool] shell\nargs: {\"command\":\"ls\"}\nresult: file.go"; len(copied) != 1 || copied[0] != want {
			t.Errorf("copied %q, want %q", copied, want)
		}
		if m.statusMsg != c.want {
			t.Errorf("status = %q, want %q", m.statusMsg, c.want)
		}
		if update(m, ctrlYKey) == nil {
			t.Error("no new copy after the first one ended")
		}
	}
}

func TestCopyStopsWaitingAfterTheTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		m := copyModel(func(context.Context, string) error { <-release; return nil })
		start := time.Now()
		m.Update(update(m, ctrlYKey)())
		if d := time.Since(start); d != 5*time.Second {
			t.Errorf("waited %v, want 5s", d)
		}
		if want := "Copy failed: no answer after 5s"; m.statusMsg != want {
			t.Errorf("status = %q, want %q", m.statusMsg, want)
		}
	})
}
