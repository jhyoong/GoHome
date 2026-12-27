package agent

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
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

	mustTurn(t, a, sess)
	a.Prompt.Env = "Working directory: /x"
	mustTurn(t, a, sess)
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

func TestRun_ApprovalShowsShellDir(t *testing.T) {
	turn1 := toolUseTurn("tc1", "fake", `{}`)
	turn2 := finalTurn("done")
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	var got guard.ApprovalRequest
	fe := &fakeRecorder{approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		got = req
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), &fakeTool{name: "fake", content: "out"})
	sub := filepath.Join(sess.CWD(), "sub")
	sess.SetDir(sub)

	mustRun(t, a, sess)
	if got.Dir != sub {
		t.Errorf("ApprovalRequest.Dir = %q, want %q", got.Dir, sub)
	}
}

func TestRun_ToolCallDoneHasShellDir(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolUseTurn("tc1", "fake", `{}`), toolUseTurn("tc2", "fake", `{}`), finalTurn("done")}}
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.AllowOnce}}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), &fakeTool{name: "fake", content: "out"})
	sub := filepath.Join(sess.CWD(), "sub")
	fe.onEmit = func(ev Event) {
		if ev.Kind == EventToolResult {
			sess.SetDir(sub)
		}
	}
	mustRun(t, a, sess)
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
