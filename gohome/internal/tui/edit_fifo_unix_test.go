//go:build unix

package tui

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

func TestEditOfANamedPipeDoesNotBlockUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	in := toolInput(t, map[string]any{"path": path, "old_string": "old", "new_string": "new"})
	for name, send := range map[string]func(*Model){
		"chat": func(m *Model) {
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
				Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "edit", InputJSON: string(in)}})
		},
		"prompt": func(m *Model) { sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "edit", Input: in}) },
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(200, 24)
			done := make(chan struct{})
			go func() {
				defer close(done)
				send(m)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Update hangs on a named pipe")
			}
			requireView(t, m, "- old", "+ new")
			if name == "prompt" {
				requireView(t, m, "cannot read the file")
			}
		})
	}
}
