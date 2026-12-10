package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// TestTurn_ChannelClosedWithoutTurnDone verifies that a stream channel that
// closes without EventTurnDone is an error, not a completed turn.
func TestTurn_ChannelClosedWithoutTurnDone(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "partial"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if !errors.Is(err, common.ErrStreamEndedEarly) {
		t.Fatalf("Turn error = %v, want common.ErrStreamEndedEarly", err)
	}
	if len(sess.History) != 0 {
		t.Errorf("sess.History length: got %d, want 0", len(sess.History))
	}
	if fe.count(EventTurnDone) > 0 {
		t.Error("unexpected EventTurnDone for a stream that ended early")
	}
	if n := fe.count(EventError); n != 1 {
		t.Errorf("EventError count: got %d, want 1", n)
	}
}

// TestTurn_TokenLimitStopReasonEmitsNotice verifies that max_tokens (Anthropic)
// and length (OpenAI) stop reasons show a notice to the user.
func TestTurn_TokenLimitStopReasonEmitsNotice(t *testing.T) {
	for _, reason := range []string{"max_tokens", "length"} {
		t.Run(reason, func(t *testing.T) {
			events := []common.StreamEvent{
				{Kind: common.EventTextDelta, TextDelta: "cut"},
				{Kind: common.EventTurnDone, StopReason: reason},
			}
			client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)

			if _, _, err := a.Turn(context.Background(), sess); err != nil {
				t.Fatalf("Turn: %v", err)
			}
			var notices int
			for _, ev := range fe.events {
				if ev.Kind == EventNotice {
					notices++
					if ev.Notice == "" {
						t.Error("EventNotice has empty Notice text")
					}
				}
			}
			if notices != 1 {
				t.Errorf("EventNotice count: got %d, want 1", notices)
			}
		})
	}
}

// TestTurn_InvalidToolJSONStoredAsEmptyObject verifies that a tool call with
// invalid input JSON is stored as {} and marked invalid.
func TestTurn_InvalidToolJSONStoredAsEmptyObject(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{"command": "rm -rf build`},
		{Kind: common.EventTurnDone, StopReason: "max_tokens"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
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

// TestRun_InvalidToolJSONNotExecuted reproduces a truncated tool call. The
// tool must not run, an error result must be recorded, and the next request
// must hold only valid tool input JSON.
func TestRun_InvalidToolJSONNotExecuted(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{"command": "rm -rf build`},
		{Kind: common.EventTurnDone, StopReason: "max_tokens"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "retrying"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	count := 0
	reg := tools.NewRegistry()
	reg.Register(&countingTool{fakeTool: &fakeTool{name: "fake", content: "ran"}, count: &count})

	// Deny every approval: the invalid call must never reach the guard.
	fe := &fakeRecorder{}
	g := compileDenyGuard(t, fe)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if count != 0 {
		t.Errorf("tool executed %d times, want 0", count)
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

	var sawResult bool
	for _, ev := range fe.events {
		if ev.Kind == EventToolResult && ev.ToolCallID == "tc1" {
			sawResult = true
		}
	}
	if !sawResult {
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

	if err := a.State.Writer().Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(sess.CWD(), "session.jsonl"))
	if err != nil {
		t.Fatalf("read jsonl: %v", err)
	}
	if got := countToolResultLines(t, string(raw), "tc1"); got != 1 {
		t.Errorf("tool_result lines for tc1 = %d, want 1\n%s", got, raw)
	}
	if strings.Contains(string(raw), `"approval"`) {
		t.Errorf("invalid call must not go through the guard\n%s", raw)
	}
}

// cancelMidStreamClient sends one text delta, then waits for ctx to be
// cancelled and closes the channel without EventTurnDone.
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

// TestCompact_StreamErrorKeepsHistory verifies that a compaction whose stream
// is cancelled mid-way, or closes without EventTurnDone while ctx is still
// live, is an error, leaves the history unchanged and writes no Compaction
// event.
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
