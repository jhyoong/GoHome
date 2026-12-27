package agent

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
)

func TestTurn_InvalidToolJSONStoredAsEmptyObject(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{"command": "rm -rf build`},
		{Kind: common.EventTurnDone, StopReason: "max_tokens"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	mustTurn(t, a, sess)
	if len(sess.History) != 1 {
		t.Fatalf("sess.History length: got %d, want 1", len(sess.History))
	}
	b := sess.History[0].Content[0]
	if b.InputJSON != "{}" {
		t.Errorf("InputJSON: got %q, want {}", b.InputJSON)
	}
	if !b.InvalidInput {
		t.Error("InvalidInput: got false, want true")
	}
}

func TestRun_InvalidToolJSONNotExecuted(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{"command": "rm -rf build`},
		{Kind: common.EventTurnDone, StopReason: "max_tokens"},
	}
	turn2 := finalTurn("retrying")
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	tool := &fakeTool{name: "fake"}

	fe := &fakeRecorder{}
	g := askGuard(t, fe)
	a, sess := newTestAgentWithGuard(t, client, fe, g, tool)

	mustRun(t, a, sess)
	if tool.runs != 0 {
		t.Errorf("tool executed %d times, want 0", tool.runs)
	}

	const wantMsg = "arguments were truncated or invalid JSON, retry"
	if len(sess.History) != 3 {
		t.Fatalf("sess.History length: got %d, want 3", len(sess.History))
	}
	res := sess.History[1]
	if res.Role != common.RoleTool || len(res.Content) != 1 {
		t.Fatalf("tool result message = %+v", res)
	}
	if !res.Content[0].IsError || res.Content[0].ResultText != wantMsg || res.Content[0].ToolUseID != "tc1" {
		t.Errorf("tool result block = %+v", res.Content[0])
	}

	if ev, ok := fe.first(EventToolResult); !ok || ev.ToolCallID != "tc1" {
		t.Error("no EventToolResult for tc1")
	}

	if len(client.Requests()) != 2 {
		t.Fatalf("requests: got %d, want 2", len(client.Requests()))
	}
	for _, m := range client.Requests()[1].Messages {
		for _, b := range m.Content {
			if b.Kind == common.BlockToolUse && !json.Valid([]byte(b.InputJSON)) {
				t.Errorf("next request holds invalid tool input %q", b.InputJSON)
			}
		}
	}

	raw := sessionFile(t, a, sess)
	if got := countToolResultLines(t, raw, "tc1"); got != 1 {
		t.Errorf("tool_result lines for tc1 = %d, want 1\n%s", got, raw)
	}
	if strings.Contains(raw, `"approval"`) {
		t.Errorf("invalid call must not go through the guard\n%s", raw)
	}
}

type cancelMidStreamClient struct {
	cancel context.CancelFunc
}

func (c *cancelMidStreamClient) Stream(ctx context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 1)
	go func() {
		defer close(ch)
		ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "partial"}
		c.cancel()
		<-ctx.Done()
	}()
	return ch, nil
}

func TestCompact_StreamErrorKeepsHistory(t *testing.T) {
	tests := []struct {
		name    string
		client  func(cancel context.CancelFunc) common.Client
		wantErr func(error) bool
	}{
		{
			name:    "cancel mid stream",
			client:  func(cancel context.CancelFunc) common.Client { return &cancelMidStreamClient{cancel: cancel} },
			wantErr: func(err error) bool { return err != nil },
		},
		{
			name: "error in the stream",
			client: func(context.CancelFunc) common.Client {
				return &llmtest.Client{Events: []common.StreamEvent{{Kind: common.EventError, Err: context.DeadlineExceeded}}}
			},
			wantErr: func(err error) bool { return errors.Is(err, context.DeadlineExceeded) },
		},
		{
			name: "stream ends early",
			client: func(context.CancelFunc) common.Client {
				events := []common.StreamEvent{{Kind: common.EventTextDelta, TextDelta: "partial summary"}}
				return &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			},
			wantErr: func(err error) bool { return errors.Is(err, common.ErrStreamEndedEarly) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fe := &fakeRecorder{}
			a, sess, w := newTestAgent(t, tt.client(cancel), fe)

			sess.History = chat("first", "reply", "second", "reply2", "third", "reply3", "fourth", "reply4")
			orig := make([]common.Message, len(sess.History))
			copy(orig, sess.History)

			if err := a.compact(ctx, sess, false); !tt.wantErr(err) {
				t.Fatalf("compact error = %v, not the expected error", err)
			}

			if len(sess.History) != len(orig) {
				t.Fatalf("history length: got %d, want %d", len(sess.History), len(orig))
			}
			for i := range orig {
				if sess.History[i].Content[0].Text != orig[i].Content[0].Text {
					t.Errorf("History[%d] = %q, want %q", i, sess.History[i].Content[0].Text, orig[i].Content[0].Text)
				}
			}
			if fe.count(EventCompacted) > 0 {
				t.Error("unexpected EventCompacted")
			}

			path := filepath.Join(sess.CWD(), "session.jsonl")
			for _, m := range readJSONLEvents(t, w, path) {
				if jsonString(m, "type") == "compaction" {
					t.Error("Compaction event was written")
				}
			}
		})
	}
}
