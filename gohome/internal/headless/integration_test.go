package headless_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// fakeClient is a minimal common.Client that returns a canned response.
type fakeClient struct {
	response string
}

func (c *fakeClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 3)
	ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: c.response}
	ch <- common.StreamEvent{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 10, OutputTokens: 5}}
	close(ch)
	return ch, nil
}

// newTestAgent builds an agent that answers "Hello!" to every message, with
// yolo on and a session file in a temp dir.
func newTestAgent(t *testing.T, fe *headless.Frontend, id string) (*agent.Agent, *session.Session) {
	t.Helper()
	dir := t.TempDir()
	sess := session.NewSession(id, dir, "fake-model", "fake")
	writer, err := session.OpenWriter(filepath.Join(dir, "test.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })

	wl, _ := guard.LoadWhitelist("", "")
	g := guard.NewGuard(wl, fe, nil)
	g.SetYolo(true)

	return &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    agent.NewSessionState(sess, writer, &fakeClient{response: "Hello!"}),
		Prompt:   sysprompt.Prompt{Identity: "You are a test agent."},
	}, sess
}

func TestHeadless_EndToEnd(t *testing.T) {
	var buf bytes.Buffer
	fe := headless.NewFrontend(false, &buf, headless.Options{Policy: headless.PolicyYolo})

	a, sess := newTestAgent(t, fe, "test-id")

	a.AddUserMessage(sess, "say hello")

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("agent.Run failed: %v", err)
	}

	got := fe.FinalText()
	if got != "Hello!" {
		t.Errorf("FinalText() = %q, want %q", got, "Hello!")
	}
}

func TestHeadless_Interactive_MultiTurn(t *testing.T) {
	input := strings.NewReader(
		"{\"type\":\"user_message\",\"content\":\"say hello\"}\n" +
			"{\"type\":\"user_message\",\"content\":\"say goodbye\"}\n" +
			"{\"type\":\"exit\"}\n",
	)
	var buf bytes.Buffer
	fe := headless.NewInteractiveFrontend(input, true, &buf, headless.Options{Policy: headless.PolicyYolo})

	a, sess := newTestAgent(t, fe, "test-interactive")

	ctx := context.Background()
	turnCount := 0
	var loopErr error
	for {
		text, inputErr := fe.AwaitUserInput(ctx)
		if inputErr != nil {
			loopErr = inputErr
			break
		}
		a.AddUserMessage(sess, text)
		runErr := a.Run(ctx, sess)
		if runErr != nil {
			t.Fatalf("agent.Run failed on turn %d: %v", turnCount+1, runErr)
		}
		turnCount++
	}

	if !errors.Is(loopErr, headless.ErrExit) {
		t.Fatalf("expected loop to end with ErrExit, got %v", loopErr)
	}
	if turnCount != 2 {
		t.Errorf("expected 2 turns, got %d", turnCount)
	}

	output := buf.String()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 4 {
		t.Errorf("expected at least 4 output lines (2 events per turn), got %d", len(lines))
	}
	if !strings.Contains(output, "Hello!") {
		t.Errorf("expected output to contain agent response, got %q", output)
	}
}
