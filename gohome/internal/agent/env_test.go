package agent

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestEnvBlock(t *testing.T) {
	got := EnvBlock("/work/proj")
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	want := "Working directory: /work/proj (shell commands already run here; do not cd to it)\nPlatform: " + runtime.GOOS + "\nShell: " + shell
	if got != want {
		t.Errorf("EnvBlock = %q, want %q", got, want)
	}
}

func TestTurnAppendsEnvToSystem(t *testing.T) {
	client := &llmtest.Client{Turns: textTurns("a", "b")}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	a.Prompt.Env = "Working directory: /x"
	if _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(client.Requests()) != 2 {
		t.Fatalf("requests = %d, want 2", len(client.Requests()))
	}
	if client.Requests()[0].System != "you are a test assistant" {
		t.Errorf("system without env = %q", client.Requests()[0].System)
	}
	if want := "you are a test assistant\n\nWorking directory: /x"; client.Requests()[1].System != want {
		t.Errorf("system with env = %q, want %q", client.Requests()[1].System, want)
	}
}

func TestSpawnCopiesEnvToChild(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("ok")}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Prompt.Env = "Working directory: /x"
	if _, _, err := a.Spawn(context.Background(), "task", "be brief", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(client.Requests()) != 1 {
		t.Fatalf("requests = %d, want 1", len(client.Requests()))
	}
	if !strings.HasSuffix(client.Requests()[0].System, "\n\nWorking directory: /x") || !strings.HasPrefix(client.Requests()[0].System, "be brief") {
		t.Errorf("child system = %q", client.Requests()[0].System)
	}
}

func TestRun_ApprovalShowsShellDir(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "out"})

	var got guard.ApprovalRequest
	fe := &fakeRecorder{approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		got = req
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)
	sub := filepath.Join(sess.CWD(), "sub")
	sess.SetDir(sub)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Dir != sub {
		t.Errorf("ApprovalRequest.Dir = %q, want %q", got.Dir, sub)
	}
}

func TestRun_ToolCallDoneHasShellDir(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}, {
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}, {
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}}}
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.AllowOnce}}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "out"})
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)
	sub := filepath.Join(sess.CWD(), "sub")
	fe.onEmit = func(ev Event) {
		if ev.Kind == EventToolResult {
			sess.SetDir(sub)
		}
	}
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var got []string
	for _, ev := range fe.events {
		if ev.Kind == EventToolCallDone {
			got = append(got, ev.Dir)
		}
	}
	if want := []string{"", sub}; !slices.Equal(got, want) {
		t.Errorf("dirs = %q, want %q", got, want)
	}
}
