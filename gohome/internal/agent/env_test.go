package agent

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestEnvBlock(t *testing.T) {
	got := EnvBlock("/work/proj")
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	want := "Working directory: /work/proj\nPlatform: " + runtime.GOOS + "\nShell: " + shell
	if got != want {
		t.Errorf("EnvBlock = %q, want %q", got, want)
	}
}

func TestTurnAppendsEnvToSystem(t *testing.T) {
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("a", "b")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	a.Env = "Working directory: /x"
	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	if reqs[0].System != "you are a test assistant" {
		t.Errorf("system without env = %q", reqs[0].System)
	}
	if want := "you are a test assistant\n\nWorking directory: /x"; reqs[1].System != want {
		t.Errorf("system with env = %q, want %q", reqs[1].System, want)
	}
}

func TestSpawnCopiesEnvToChild(t *testing.T) {
	home := t.TempDir()
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("ok")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Env = "Working directory: /x"
	if _, _, err := a.Spawn(context.Background(), "task", "be brief", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	if !strings.HasSuffix(reqs[0].System, "\n\nWorking directory: /x") || !strings.HasPrefix(reqs[0].System, "be brief") {
		t.Errorf("child system = %q", reqs[0].System)
	}
}
