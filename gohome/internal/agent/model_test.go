package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func doneClient() *llmtest.Client {
	return &llmtest.Client{Events: []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "end_turn"}}}
}

func TestModelSwitchDuringTurn_NoRace(t *testing.T) {
	client := doneClient()
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			a.State.SetModelSettings(ModelSettings{Name: "new-model", MaxTokens: 100})
		}
	}()
	for i := 0; i < 100; i++ {
		if _, err := a.Turn(context.Background(), sess); err != nil {
			t.Fatalf("Turn: %v", err)
		}
	}
	<-done
}

func TestResumeSwap_UsesCurrentModel(t *testing.T) {
	client := doneClient()
	a, _, _ := newTestAgent(t, client, &fakeRecorder{})
	current := a.State.ModelSettings().Name

	dir := t.TempDir()
	resumed := session.NewSession("old-sess", dir, "old-model", "old-cfg")
	if err := a.State.Swap("resume old-sess", SwapTarget{Session: resumed, Path: filepath.Join(dir, "old.jsonl")}); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	t.Cleanup(func() { _ = a.State.Writer().Close() })

	if _, err := a.Turn(context.Background(), a.State.Session()); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if got := client.Last().Model; got != current {
		t.Errorf("request model = %q, want %q", got, current)
	}
	if resumed.Model != current || resumed.ModelConfig != "anthropic" {
		t.Errorf("resumed session model = %q/%q, want %q/anthropic", resumed.Model, resumed.ModelConfig, current)
	}
}

func TestSpawn_ChildUsesActiveModelSettings(t *testing.T) {
	client := doneClient()
	a := buildSpawnParent(t, client, t.TempDir())
	want := ModelSettings{Name: "switched", ConfigName: "cfg2", MaxTokens: 777, Thinking: common.ThinkingModeBudget, ThinkingBudget: 55, ReasoningEffort: "low"}
	a.State.SetModelSettings(want)

	if _, _, err := a.Spawn(context.Background(), "task", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	req := client.Last()
	if req.Model != want.Name || req.MaxTokens != want.MaxTokens ||
		req.Thinking != want.Thinking || req.ThinkingBudget != want.ThinkingBudget || req.ReasoningEffort != want.ReasoningEffort {
		t.Errorf("child request = %q/%d/%q/%d/%q, want %+v", req.Model, req.MaxTokens, req.Thinking, req.ThinkingBudget, req.ReasoningEffort, want)
	}
}

type switchOnChildSteer struct {
	fakeRecorder
	switchModel func()
}

func (f *switchOnChildSteer) ChildSteerCh() <-chan string {
	if f.switchModel != nil {
		f.switchModel()
		f.switchModel = nil
	}
	return nil
}

func TestSpawn_ModelSwitchKeepsPair(t *testing.T) {
	for _, resume := range []bool{false, true} {
		name := "new"
		if resume {
			name = "resume"
		}
		t.Run(name, func(t *testing.T) {
			clientA, clientB := doneClient(), doneClient()
			fe := &switchOnChildSteer{}
			a := buildSpawnParent(t, clientA, t.TempDir())
			a.Frontend = fe
			a.State.SetModelSettings(ModelSettings{Name: "model-a"})
			resumeID := ""
			if resume {
				if _, _, err := a.Spawn(context.Background(), "first", "", ""); err != nil {
					t.Fatalf("Spawn: %v", err)
				}
				resumeID = "parent-sess-sub-1"
			}

			fe.switchModel = func() { a.State.SetClientAndModel(clientB, ModelSettings{Name: "model-b"}) }
			if _, _, err := a.Spawn(context.Background(), "task", "", resumeID); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			for _, req := range clientB.Requests() {
				t.Errorf("client of model-b got a request for %q", req.Model)
			}
			if got := clientA.Last().Model; got != "model-a" {
				t.Errorf("client of model-a got model %q, want model-a", got)
			}
		})
	}
}

func TestCompact_ModelSwitchKeepsPair(t *testing.T) {
	summary := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	clientA := &llmtest.Client{Events: summary}
	clientB := &llmtest.Client{Events: summary}
	sess := session.NewSession("s1", t.TempDir(), "a", "cfg")
	a := &Agent{Frontend: &fakeRecorder{}, State: NewSessionState(sess, nil, clientA)}
	a.State.SetModelSettings(ModelSettings{Name: "a"})

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			a.State.SetClientAndModel(clientB, ModelSettings{Name: "b"})
			a.State.SetClientAndModel(clientA, ModelSettings{Name: "a"})
		}
	}()
	for range 300 {
		sess.History = longRunHistory()
		if err := a.compact(context.Background(), sess, true); err != nil {
			t.Fatalf("compact: %v", err)
		}
	}
	close(stop)
	<-done

	for name, c := range map[string]*llmtest.Client{"a": clientA, "b": clientB} {
		for _, req := range c.Requests() {
			if req.Model != name {
				t.Fatalf("client of model %s got a request for model %q", name, req.Model)
			}
		}
	}
}
