package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// fakeClient is a fake common.Client that replays a scripted sequence of events.
type fakeClient struct {
	// sequences is a list of event slices; each call to Stream pops from the front.
	sequences [][]common.StreamEvent
	callCount int
	// retry is the policy reported by RetryPolicy.
	retry common.RetryPolicy
}

func (c *fakeClient) RetryPolicy() common.RetryPolicy { return c.retry }

// fixedRetry returns a fixed-mode policy with n retries and wait d.
func fixedRetry(n int, d time.Duration) common.RetryPolicy {
	return common.RetryPolicy{Mode: common.RetryModeFixed, MaxRetries: n, Base: d}
}

func (c *fakeClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	if c.callCount >= len(c.sequences) {
		// Return an empty channel that is already closed.
		ch := make(chan common.StreamEvent)
		close(ch)
		return ch, nil
	}
	events := c.sequences[c.callCount]
	c.callCount++
	ch := make(chan common.StreamEvent, len(events))
	for _, ev := range events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

// newTestAgent creates a minimal Agent wired to a temp session file.
// NOTE: Guard is left nil. This is only safe for Turn-only tests where
// no tool dispatching occurs (Run/dispatchTool would panic on a nil Guard).
func newTestAgent(t *testing.T, client common.Client, fe Frontend) (*Agent, *session.Session, *session.Writer) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })

	sess := session.NewSession("sess-test", dir, "claude-3-5-haiku", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Frontend: fe,
		State:    NewSessionState(sess, w, client),
		Prompt:   sysprompt.Prompt{Identity: "you are a test assistant"},
	}
	return a, sess, w
}

// readJSONLEvents reads and decodes every JSONL line from path.
func readJSONLEvents(t *testing.T, w *session.Writer, path string) []map[string]json.RawMessage {
	t.Helper()
	// Close the writer first to flush.
	if err := w.Close(); err != nil {
		t.Fatalf("writer Close: %v", err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open session file: %v", err)
	}
	defer func() { _ = f.Close() }()

	var out []map[string]json.RawMessage
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("unmarshal JSONL line: %v\nraw: %s", err, line)
		}
		out = append(out, m)
	}
	return out
}

// TestTurn_TextDeltaAndTurnDone verifies:
//   - text deltas are forwarded to the frontend as EventTokenDelta events
//   - sess.History gains one assistant message with the concatenated text
//   - EventUsageUpdated and EventTurnDone are emitted after the stream
//   - an AssistantMessage event is persisted to the writer
func TestTurn_TextDeltaAndTurnDone(t *testing.T) {
	usage := &common.Usage{InputTokens: 10, OutputTokens: 5}
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "Hello"},
		{Kind: common.EventTextDelta, TextDelta: ", world"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: usage},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}

	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}

	sess := session.NewSession("sess-test", dir, "claude-3-5-haiku", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Frontend: fe,
		State:    NewSessionState(sess, w, client),
		Prompt:   sysprompt.Prompt{Identity: "system prompt"},
	}

	stopReason, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if stopReason != "end_turn" {
		t.Errorf("stopReason: got %q, want %q", stopReason, "end_turn")
	}

	// History should have one assistant message.
	if len(sess.History) != 1 {
		t.Fatalf("sess.History length: got %d, want 1", len(sess.History))
	}
	msg := sess.History[0]
	if msg.Role != common.RoleAssistant {
		t.Errorf("role: got %v, want RoleAssistant", msg.Role)
	}
	if len(msg.Content) != 1 {
		t.Fatalf("content blocks: got %d, want 1", len(msg.Content))
	}
	if msg.Content[0].Kind != common.BlockText {
		t.Errorf("block kind: got %v, want BlockText", msg.Content[0].Kind)
	}
	if msg.Content[0].Text != "Hello, world" {
		t.Errorf("text: got %q, want %q", msg.Content[0].Text, "Hello, world")
	}

	// Check Frontend events: two token_delta + one usage_updated + one turn_done.
	wantKinds := []EventKind{EventTokenDelta, EventTokenDelta, EventUsageUpdated, EventTurnDone}
	if len(fe.events) != len(wantKinds) {
		t.Fatalf("frontend events: got %d, want %d\nevents: %+v", len(fe.events), len(wantKinds), fe.events)
	}
	for i, wk := range wantKinds {
		if fe.events[i].Kind != wk {
			t.Errorf("fe.events[%d].Kind: got %v, want %v", i, fe.events[i].Kind, wk)
		}
	}
	if fe.events[0].TextDelta != "Hello" {
		t.Errorf("first delta: got %q, want %q", fe.events[0].TextDelta, "Hello")
	}
	if fe.events[1].TextDelta != ", world" {
		t.Errorf("second delta: got %q, want %q", fe.events[1].TextDelta, ", world")
	}
	if fe.events[2].Usage != usage {
		t.Errorf("usage event: usage pointer mismatch")
	}
	if fe.events[3].StopReason != "end_turn" {
		t.Errorf("turn_done StopReason: got %q, want %q", fe.events[3].StopReason, "end_turn")
	}

	// Verify writer persisted an AssistantMessage.
	lines := readJSONLEvents(t, w, path)
	var foundAssistant bool
	for _, m := range lines {
		var typStr string
		if err := json.Unmarshal(m["type"], &typStr); err != nil {
			continue
		}
		if typStr == "assistant_message" {
			foundAssistant = true
			var stopRaw string
			if err := json.Unmarshal(m["stopReason"], &stopRaw); err != nil {
				t.Errorf("stopReason unmarshal: %v", err)
			} else if stopRaw != "end_turn" {
				t.Errorf("assistant_message stopReason: got %q, want %q", stopRaw, "end_turn")
			}
		}
	}
	if !foundAssistant {
		t.Errorf("no assistant_message event found in JSONL")
	}
}

// TestTurn_ToolUseBlock verifies that a tool_use block is accumulated and
// forwarded as EventToolCallDone.
func TestTurn_ToolUseBlock(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "thinking..."},
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "read", InputJSON: `{"path":"/tmp/x"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	stopReason, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if stopReason != "tool_use" {
		t.Errorf("stopReason: got %q, want %q", stopReason, "tool_use")
	}

	// History: one assistant message.
	if len(sess.History) != 1 {
		t.Fatalf("sess.History length: got %d, want 1", len(sess.History))
	}
	blocks := sess.History[0].Content
	// Expect: text block first, then tool_use block.
	if len(blocks) != 2 {
		t.Fatalf("blocks count: got %d, want 2", len(blocks))
	}
	if blocks[0].Kind != common.BlockText {
		t.Errorf("blocks[0].Kind: got %v, want BlockText", blocks[0].Kind)
	}
	if blocks[1].Kind != common.BlockToolUse {
		t.Errorf("blocks[1].Kind: got %v, want BlockToolUse", blocks[1].Kind)
	}
	if blocks[1].ToolUseID != "tc1" {
		t.Errorf("ToolUseID: got %q, want tc1", blocks[1].ToolUseID)
	}
	if blocks[1].ToolName != "read" {
		t.Errorf("ToolName: got %q, want read", blocks[1].ToolName)
	}

	// Frontend should have seen a EventToolCallDone event.
	var sawToolDone bool
	for _, ev := range fe.events {
		if ev.Kind == EventToolCallDone {
			sawToolDone = true
			if ev.ToolCallID != "tc1" {
				t.Errorf("ToolCallID: got %q, want tc1", ev.ToolCallID)
			}
		}
	}
	if !sawToolDone {
		t.Errorf("no EventToolCallDone in frontend events")
	}
}

// TestTurn_StreamError verifies that a common.EventError surfaces as Turn returning err.
func TestTurn_StreamError(t *testing.T) {
	streamErr := context.DeadlineExceeded
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "partial"},
		{Kind: common.EventError, Err: streamErr},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err == nil {
		t.Fatal("expected error from Turn, got nil")
	}

	// Frontend should have received an EventError.
	var sawErr bool
	for _, ev := range fe.events {
		if ev.Kind == EventError {
			sawErr = true
		}
	}
	if !sawErr {
		t.Errorf("frontend did not receive EventError")
	}
	_ = sess
}

func TestTurn_ThinkingThenText(t *testing.T) {
	usage := &common.Usage{InputTokens: 5, OutputTokens: 3}
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "reasoning..."},
		{Kind: common.EventThinkingDone},
		{Kind: common.EventTextDelta, TextDelta: "The answer"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: usage},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	stopReason, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if stopReason != "end_turn" {
		t.Errorf("stopReason: got %q", stopReason)
	}

	// Frontend should have received thinking_delta, thinking_done, token_delta, usage, turn_done.
	wantKinds := []EventKind{EventThinkingDelta, EventThinkingDone, EventTokenDelta, EventUsageUpdated, EventTurnDone}
	if len(fe.events) != len(wantKinds) {
		t.Fatalf("frontend events: got %d, want %d\nevents: %+v", len(fe.events), len(wantKinds), fe.events)
	}
	for i, wk := range wantKinds {
		if fe.events[i].Kind != wk {
			t.Errorf("fe.events[%d].Kind: got %v, want %v", i, fe.events[i].Kind, wk)
		}
	}
	if fe.events[0].ThinkingDelta != "reasoning..." {
		t.Errorf("thinking delta: got %q", fe.events[0].ThinkingDelta)
	}

	// History should have one assistant message with thinking + text.
	if len(sess.History) != 1 {
		t.Fatalf("history: got %d", len(sess.History))
	}
	blocks := sess.History[0].Content
	if len(blocks) != 2 {
		t.Fatalf("blocks count: got %d, want 2", len(blocks))
	}
	if blocks[0].Kind != common.BlockThinking {
		t.Errorf("blocks[0].Kind: got %v, want BlockThinking", blocks[0].Kind)
	}
	if blocks[0].Text != "reasoning..." {
		t.Errorf("thinking text: got %q, want %q", blocks[0].Text, "reasoning...")
	}
	if blocks[1].Kind != common.BlockText {
		t.Errorf("blocks[1].Kind: got %v, want BlockText", blocks[1].Kind)
	}
	if blocks[1].Text != "The answer" {
		t.Errorf("text: got %q, want %q", blocks[1].Text, "The answer")
	}
}

// TestTurn_TextOnlyNoToolUse verifies no tool_use block produces a pure-text assistant message.
func TestTurn_TextOnlyNoToolUse(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "pure text"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(sess.History) != 1 {
		t.Fatalf("history length: got %d", len(sess.History))
	}
	if len(sess.History[0].Content) != 1 {
		t.Errorf("expected 1 block (text only), got %d", len(sess.History[0].Content))
	}
}

func TestTurn_ThinkingWithSignature(t *testing.T) {
	usage := &common.Usage{InputTokens: 5, OutputTokens: 3}
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "deep thought"},
		{Kind: common.EventThinkingDone, Signature: "sig-abc-123"},
		{Kind: common.EventTextDelta, TextDelta: "The answer is 42"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: usage},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}

	if len(sess.History) != 1 {
		t.Fatalf("history len = %d, want 1", len(sess.History))
	}
	blocks := sess.History[0].Content
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	if blocks[0].Kind != common.BlockThinking {
		t.Errorf("blocks[0].Kind = %v, want BlockThinking", blocks[0].Kind)
	}
	if blocks[0].Text != "deep thought" {
		t.Errorf("thinking text = %q, want %q", blocks[0].Text, "deep thought")
	}
	if blocks[0].Signature != "sig-abc-123" {
		t.Errorf("thinking signature = %q, want %q", blocks[0].Signature, "sig-abc-123")
	}
	if blocks[1].Kind != common.BlockText {
		t.Errorf("blocks[1].Kind = %v, want BlockText", blocks[1].Kind)
	}
}

func TestTurn_ThinkingWithoutSignature(t *testing.T) {
	usage := &common.Usage{InputTokens: 5, OutputTokens: 3}
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "openai reasoning"},
		{Kind: common.EventThinkingDone},
		{Kind: common.EventTextDelta, TextDelta: "Result"},
		{Kind: common.EventTurnDone, StopReason: "stop", Usage: usage},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}

	blocks := sess.History[0].Content
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	if blocks[0].Kind != common.BlockThinking {
		t.Errorf("blocks[0].Kind = %v, want BlockThinking", blocks[0].Kind)
	}
	if blocks[0].Text != "openai reasoning" {
		t.Errorf("thinking text = %q", blocks[0].Text)
	}
	if blocks[0].Signature != "" {
		t.Errorf("thinking signature = %q, want empty", blocks[0].Signature)
	}
}

type errClient struct{ err error }

func (c *errClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	return nil, c.err
}

func countErrorEvents(fe *fakeRecorder) (n int, last Event) {
	for _, ev := range fe.events {
		if ev.Kind == EventError {
			n++
			last = ev
		}
	}
	return n, last
}

func TestTurn_NilClientReturnsError(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, nil, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err == nil {
		t.Fatal("expected error for nil client")
	}
	n, ev := countErrorEvents(fe)
	if n != 1 {
		t.Fatalf("EventError count: got %d, want 1", n)
	}
	if ev.SessionID != sess.ID || ev.ErrMessage == "" {
		t.Errorf("bad EventError: %+v", ev)
	}
}

func TestTurn_StreamErrorEmitsEventError(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &errClient{err: errors.New("boom")}, fe)

	_, _, err := a.Turn(context.Background(), sess)
	if err == nil {
		t.Fatal("expected error")
	}
	n, ev := countErrorEvents(fe)
	if n != 1 {
		t.Fatalf("EventError count: got %d, want 1", n)
	}
	if ev.ErrMessage != "boom" || ev.Err == nil {
		t.Errorf("bad EventError: %+v", ev)
	}
}

func TestTurn_StreamErrorOnCancelNotEmitted(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &errClient{err: context.Canceled}, fe)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, _, err := a.Turn(ctx, sess); err == nil {
		t.Fatal("expected error")
	}
	if n, _ := countErrorEvents(fe); n != 0 {
		t.Errorf("EventError count: got %d, want 0", n)
	}
}

// TestTurn_BlocksInArrivalOrder checks that each thinking block keeps its own
// signature, blocks keep their streamed order, signature-only thinking blocks
// (display "omitted") are kept, and redacted_thinking is stored unchanged.
func TestTurn_BlocksInArrivalOrder(t *testing.T) {
	usage := &common.Usage{InputTokens: 5, OutputTokens: 3}
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "first "},
		{Kind: common.EventThinkingDelta, ThinkingDelta: "thought"},
		{Kind: common.EventThinkingDone, Signature: "sig-1"},
		{Kind: common.EventTextDelta, TextDelta: "Let me look."},
		{Kind: common.EventToolCallDone, ToolCallID: "tu1", ToolName: "shell", InputJSON: `{"cmd":"ls"}`},
		{Kind: common.EventThinkingDone, Signature: "sig-2"},
		{Kind: common.EventRedactedThinking, Data: "opaque-data"},
		{Kind: common.EventThinkingDelta, ThinkingDelta: "third"},
		{Kind: common.EventThinkingDone, Signature: "sig-3"},
		{Kind: common.EventTextDelta, TextDelta: "Done."},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: usage},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}

	want := []common.Block{
		{Kind: common.BlockThinking, Text: "first thought", Signature: "sig-1"},
		{Kind: common.BlockText, Text: "Let me look."},
		{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "shell", InputJSON: `{"cmd":"ls"}`},
		{Kind: common.BlockThinking, Text: "", Signature: "sig-2"},
		{Kind: common.BlockRedactedThinking, Data: "opaque-data"},
		{Kind: common.BlockThinking, Text: "third", Signature: "sig-3"},
		{Kind: common.BlockText, Text: "Done."},
	}
	if len(sess.History) != 1 {
		t.Fatalf("history len = %d, want 1", len(sess.History))
	}
	got := sess.History[0].Content
	if len(got) != len(want) {
		t.Fatalf("blocks len = %d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("block %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestTurn_EmptyThinkingWithoutSignatureSkipped checks that an empty thinking
// block with no signature (possible on the OpenAI wire) is not stored.
func TestTurn_EmptyThinkingWithoutSignatureSkipped(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDone},
		{Kind: common.EventTextDelta, TextDelta: "Result"},
		{Kind: common.EventTurnDone, StopReason: "stop", Usage: &common.Usage{}},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	got := sess.History[0].Content
	if len(got) != 1 || got[0].Kind != common.BlockText {
		t.Fatalf("blocks = %+v, want only the text block", got)
	}
}

func TestTurn_OverloadedBeforeContentRetries(t *testing.T) {
	overloaded := fmt.Errorf("%w: busy", common.ErrOverloaded)
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{{Kind: common.EventError, Err: overloaded}},
		{
			{Kind: common.EventTextDelta, TextDelta: "ok"},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		},
	}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	client.retry = fixedRetry(1, time.Millisecond)

	stop, _, err := a.Turn(context.Background(), sess)
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if stop != "end_turn" || client.callCount != 2 {
		t.Errorf("stop=%q calls=%d, want end_turn and 2", stop, client.callCount)
	}
	if n, _ := countErrorEvents(fe); n != 0 {
		t.Errorf("retried error was shown to the frontend %d times", n)
	}
	var notices []string
	for _, ev := range fe.events {
		if ev.Kind == EventNotice {
			notices = append(notices, ev.Notice)
		}
	}
	if len(notices) != 1 || !strings.HasPrefix(notices[0], "Retry 1/1 in ") || !strings.Contains(notices[0], "busy") {
		t.Errorf("retry notices = %q, want one \"Retry 1/1 in ...: ... busy\"", notices)
	}
}

func TestTurn_OverloadedNoLimit(t *testing.T) {
	overloaded := fmt.Errorf("%w: busy", common.ErrOverloaded)
	var seqs [][]common.StreamEvent
	for range 10 {
		seqs = append(seqs, []common.StreamEvent{{Kind: common.EventError, Err: overloaded}})
	}
	seqs = append(seqs, []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "end_turn"}})
	client := &fakeClient{sequences: seqs, retry: fixedRetry(-1, 0)}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})

	stop, _, err := a.Turn(context.Background(), sess)
	if err != nil || stop != "end_turn" || client.callCount != 11 {
		t.Fatalf("stop=%q err=%v calls=%d, want end_turn after 11 calls", stop, err, client.callCount)
	}
}

func TestRetryNoticeText(t *testing.T) {
	long := strings.Repeat("x", 300)
	cases := []struct {
		info common.RetryInfo
		want string
	}{
		{common.RetryInfo{Retry: 2, MaxRetries: 3, Delay: time.Second, Err: errors.New("connection refused")}, "Retry 2/3 in 1s: connection refused"},
		{common.RetryInfo{Retry: 7, MaxRetries: -1, Delay: 30 * time.Second, Err: errors.New("http 503:\nbusy")}, "Retry 7 in 30s: http 503: busy"},
		{common.RetryInfo{Retry: 1, MaxRetries: 1, Delay: 0, Err: errors.New(long)}, "Retry 1/1 in 0s: " + long[:maxRetryErrLen] + "..."},
	}
	for _, c := range cases {
		if got := retryNoticeText(c.info); got != c.want {
			t.Errorf("retryNoticeText(%+v) = %q, want %q", c.info, got, c.want)
		}
	}
}

func TestTurn_OverloadedAfterContentFails(t *testing.T) {
	overloaded := fmt.Errorf("%w: busy", common.ErrOverloaded)
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{
			{Kind: common.EventTextDelta, TextDelta: "partial"},
			{Kind: common.EventError, Err: overloaded},
		},
		{{Kind: common.EventTurnDone, StopReason: "end_turn"}},
	}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	client.retry = fixedRetry(1, time.Millisecond)

	_, _, err := a.Turn(context.Background(), sess)
	if !errors.Is(err, common.ErrOverloaded) {
		t.Fatalf("err = %v, want ErrOverloaded", err)
	}
	if client.callCount != 1 {
		t.Errorf("calls = %d, want 1 (no retry after content)", client.callCount)
	}
}

func TestTurn_OverloadedRetriesExhausted(t *testing.T) {
	overloaded := fmt.Errorf("%w: busy", common.ErrOverloaded)
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{{Kind: common.EventError, Err: overloaded}},
		{{Kind: common.EventError, Err: overloaded}},
	}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	client.retry = fixedRetry(1, time.Millisecond)

	_, _, err := a.Turn(context.Background(), sess)
	if !errors.Is(err, common.ErrOverloaded) || client.callCount != 2 {
		t.Fatalf("err=%v calls=%d, want ErrOverloaded after 2 calls", err, client.callCount)
	}
}

func TestTurn_OverloadedRetryStopsOnCancel(t *testing.T) {
	overloaded := fmt.Errorf("%w: busy", common.ErrOverloaded)
	client := &fakeClient{sequences: [][]common.StreamEvent{
		{{Kind: common.EventError, Err: overloaded}},
	}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	client.retry = fixedRetry(1, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)

	_, _, err := a.Turn(ctx, sess)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestTurn_ManyDeltasThenToolThenText(t *testing.T) {
	var events []common.StreamEvent
	for i := 0; i < 1000; i++ {
		events = append(events, common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "x"})
	}
	events = append(events,
		common.StreamEvent{Kind: common.EventToolCallDone, ToolCallID: "t1", ToolName: "read", InputJSON: `{}`},
		common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "y"},
		common.StreamEvent{Kind: common.EventTurnDone, StopReason: "end_turn"},
	)
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	blocks := sess.History[0].Content
	if len(blocks) != 3 {
		t.Fatalf("blocks: got %d, want 3", len(blocks))
	}
	if blocks[0].Text != strings.Repeat("x", 1000) {
		t.Errorf("blocks[0].Text length %d, want 1000", len(blocks[0].Text))
	}
	if blocks[1].Kind != common.BlockToolUse {
		t.Errorf("blocks[1].Kind: got %v, want tool use", blocks[1].Kind)
	}
	if blocks[2].Text != "y" {
		t.Errorf("blocks[2].Text: got %q, want y", blocks[2].Text)
	}
}

func TestTurn_ThinkingSignatureClosesBlock(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "a"},
		{Kind: common.EventThinkingDelta, ThinkingDelta: "b"},
		{Kind: common.EventThinkingDone, Signature: "sig"},
		{Kind: common.EventTextDelta, TextDelta: "c"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	blocks := sess.History[0].Content
	if len(blocks) != 2 {
		t.Fatalf("blocks: got %d, want 2", len(blocks))
	}
	if blocks[0].Kind != common.BlockThinking || blocks[0].Text != "ab" || blocks[0].Signature != "sig" {
		t.Errorf("blocks[0]: got %+v", blocks[0])
	}
	if blocks[1].Kind != common.BlockText || blocks[1].Text != "c" {
		t.Errorf("blocks[1]: got %+v", blocks[1])
	}
}
