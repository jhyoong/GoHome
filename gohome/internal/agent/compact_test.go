package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestShouldCompact_Disabled(t *testing.T) {
	cfg := CompactConfig{Enabled: false, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 90000, OutputTokens: 5000}
	if cfg.shouldCompact(usage, 100000) {
		t.Error("shouldCompact returned true when disabled")
	}
}

func TestShouldCompact_Percentage_Below(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 70000, OutputTokens: 5000}
	if cfg.shouldCompact(usage, 100000) {
		t.Error("shouldCompact returned true below threshold")
	}
}

func TestShouldCompact_Percentage_Above(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 75000, OutputTokens: 10000}
	if !cfg.shouldCompact(usage, 100000) {
		t.Error("shouldCompact returned false above threshold")
	}
}

func TestShouldCompact_Percentage_Exact(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 75000, OutputTokens: 5000}
	if !cfg.shouldCompact(usage, 100000) {
		t.Error("shouldCompact returned false at exact threshold")
	}
}

func TestShouldCompact_Leftover_Above(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "leftover", Leftover: 32000}
	usage := common.Usage{InputTokens: 80000, OutputTokens: 10000}
	if cfg.shouldCompact(usage, 128000) {
		t.Error("shouldCompact returned true when enough tokens remain")
	}
}

func TestShouldCompact_Leftover_Below(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "leftover", Leftover: 32000}
	usage := common.Usage{InputTokens: 90000, OutputTokens: 10000}
	if !cfg.shouldCompact(usage, 128000) {
		t.Error("shouldCompact returned false when tokens below leftover")
	}
}

func TestShouldCompact_ZeroContextWindow(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 90000, OutputTokens: 5000}
	if cfg.shouldCompact(usage, 0) {
		t.Error("shouldCompact returned true with zero context window")
	}
}

func TestCompact_KeepsRecentMessages(t *testing.T) {
	summaryText := "This is the compacted summary."
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	// 8 messages: 2 prefix + 2 to summarize + 4 recent. The summarized
	// messages are longer than the summary, so it is applied.
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "first"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "second message with some detail"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply2 with some detail"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "third"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply3"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "fourth"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply4"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	// Should be: 2 prefix + summary + 4 recent = 7 messages.
	if len(sess.History) != 7 {
		t.Fatalf("len(sess.History) = %d, want 7 (prefix + summary + recent)", len(sess.History))
	}

	// First two messages should be the stable prefix (unchanged).
	if sess.History[0].Content[0].Text != "first" {
		t.Errorf("prefix[0] = %q, want 'first'", sess.History[0].Content[0].Text)
	}
	if sess.History[1].Content[0].Text != "reply" {
		t.Errorf("prefix[1] = %q, want 'reply'", sess.History[1].Content[0].Text)
	}

	// Third message should be the summary.
	want := "[Auto-compact summary]\n\n" + summaryText
	if sess.History[2].Content[0].Text != want {
		t.Errorf("summary message = %q, want %q", sess.History[2].Content[0].Text, want)
	}

	// Last message should be unchanged from original.
	last := sess.History[len(sess.History)-1]
	if last.Content[0].Text != "reply4" {
		t.Errorf("last message = %q, want 'reply4'", last.Content[0].Text)
	}
}

func TestCompact_DoesNotSplitToolPair(t *testing.T) {
	summaryText := "summary"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	// 8 messages so splitIdx = 8-4 = 4, which lands on the RoleTool
	// message at index 4. This forces the splitIdx-- boundary adjustment
	// to fire, backing splitIdx up to 3 so the assistant+tool pair stays
	// together in the kept portion.
	//
	// With prefix preservation (first 2 messages kept as stable prefix):
	//   [0] User              \  stable prefix
	//   [1] Assistant         /
	//   [2] User              -> summarized (oldMessages = history[2:3])
	//   [3] Assistant (tool_use)  <-- splitIdx backs up here
	//   [4] Tool (result)         <-- original splitIdx lands here
	//   [5] Assistant          \
	//   [6] User                > kept (recentMessages = history[3:])
	//   [7] Assistant          /
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "old"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "old reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "do something"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockText, Text: "calling tool"},
			{Kind: common.BlockToolUse, ToolUseID: "tc1", ToolName: "shell", InputJSON: `{"command":"ls"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "tc1", ResultText: "file1"},
		}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "here are your files"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "thanks"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "you're welcome"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	// After compaction: 2 prefix + summary + messages[3:8] = 8 messages total
	// (splitIdx backed up from 4 to 3, so the tool pair stays intact).
	if len(sess.History) != 8 {
		t.Fatalf("len(sess.History) = %d, want 8 (2 prefix + summary + 5 kept)", len(sess.History))
	}

	// First two messages should be stable prefix.
	if sess.History[0].Content[0].Text != "old" {
		t.Errorf("prefix[0] = %q, want 'old'", sess.History[0].Content[0].Text)
	}
	if sess.History[1].Content[0].Text != "old reply" {
		t.Errorf("prefix[1] = %q, want 'old reply'", sess.History[1].Content[0].Text)
	}

	// The tool_result message and its preceding assistant message should both
	// be in the kept portion -- never split apart.
	for i, msg := range sess.History {
		if msg.Role == common.RoleTool && i == 0 {
			t.Error("RoleTool should not be the first message (would be split from its assistant)")
		}
		if msg.Role == common.RoleTool && i > 0 {
			prev := sess.History[i-1]
			if prev.Role != common.RoleAssistant {
				t.Errorf("message before RoleTool should be assistant, got %v", prev.Role)
			}
		}
	}
}

func TestCompact_TooShortNoop(t *testing.T) {
	client := &fakeClient{}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hello"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}},
	}

	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact: got %v, want errNothingToCompact", err)
	}

	// Should not have called the LLM at all.
	if client.callCount != 0 {
		t.Errorf("client called %d times, want 0 (too short to compact)", client.callCount)
	}

	// History should be unchanged.
	if len(sess.History) != 2 {
		t.Errorf("history length changed: got %d, want 2", len(sess.History))
	}
}

func TestCompact_EmitsEvent(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	// 8 messages: 2 prefix + 2 to summarize + 4 recent
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "first"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "second"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply2"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "third"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply3"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "fourth"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply4"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	var found bool
	for _, ev := range fe.events {
		if ev.Kind == EventCompacted {
			found = true
			if ev.CompactBefore <= 0 {
				t.Errorf("CompactBefore = %d, want > 0", ev.CompactBefore)
			}
		}
	}
	if !found {
		t.Error("no EventCompacted emitted")
	}
}

func TestCompact_ErrorFromStream(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventError, Err: context.DeadlineExceeded},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	// 8 messages: 2 prefix + 2 to summarize + 4 recent
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "first"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "second"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply2"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "third"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply3"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "fourth"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply4"}}},
	}
	origLen := len(sess.History)

	err := a.compact(context.Background(), sess, false)
	if err == nil {
		t.Fatal("expected error from compact, got nil")
	}

	if len(sess.History) != origLen {
		t.Errorf("history length changed: got %d, want %d", len(sess.History), origLen)
	}
}

func TestCompact_EmptyHistoryNoop(t *testing.T) {
	fe := &fakeRecorder{}
	client := &fakeClient{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = nil
	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact: got %v, want errNothingToCompact", err)
	}

	if len(fe.events) != 0 {
		t.Errorf("expected no events, got %d", len(fe.events))
	}
	if client.callCount != 0 {
		t.Errorf("client called %d times, want 0", client.callCount)
	}
}

func TestCompact_PreservesStablePrefix(t *testing.T) {
	summaryText := "mid-conversation summary"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	// 8 messages: 2 prefix + 2 to summarize + 4 recent
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "initial prompt"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "initial response"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "middle question"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "middle answer"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "recent q1"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "recent a1"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "recent q2"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "recent a2"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	// Expected: 2 prefix + 1 summary + 4 recent = 7
	if len(sess.History) != 7 {
		t.Fatalf("len(sess.History) = %d, want 7", len(sess.History))
	}

	// Verify stable prefix is preserved exactly.
	if sess.History[0].Content[0].Text != "initial prompt" {
		t.Errorf("prefix[0] = %q, want 'initial prompt'", sess.History[0].Content[0].Text)
	}
	if sess.History[0].Role != common.RoleUser {
		t.Errorf("prefix[0].Role = %v, want RoleUser", sess.History[0].Role)
	}
	if sess.History[1].Content[0].Text != "initial response" {
		t.Errorf("prefix[1] = %q, want 'initial response'", sess.History[1].Content[0].Text)
	}
	if sess.History[1].Role != common.RoleAssistant {
		t.Errorf("prefix[1].Role = %v, want RoleAssistant", sess.History[1].Role)
	}

	// Verify summary message at index 2.
	if !strings.Contains(sess.History[2].Content[0].Text, session.CompactSummaryPrefix) {
		t.Errorf("summary message missing CompactSummaryPrefix, got %q", sess.History[2].Content[0].Text)
	}
	if !strings.Contains(sess.History[2].Content[0].Text, summaryText) {
		t.Errorf("summary message missing summary text, got %q", sess.History[2].Content[0].Text)
	}

	// Verify last 4 messages are the recent ones.
	recentTexts := []string{"recent q1", "recent a1", "recent q2", "recent a2"}
	for i, want := range recentTexts {
		got := sess.History[3+i].Content[0].Text
		if got != want {
			t.Errorf("recent[%d] = %q, want %q", i, got, want)
		}
	}
}

// capturingClient wraps fakeClient to capture the request sent to Stream.
type capturingClient struct {
	*fakeClient
	onStream func(common.Request)
}

func (c *capturingClient) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	if c.onStream != nil {
		c.onStream(req)
	}
	return c.fakeClient.Stream(ctx, req)
}

func TestCompact_StripsToolBlocks(t *testing.T) {
	summaryText := "summary with tools"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}

	var capturedReq common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: [][]common.StreamEvent{events}},
		onStream:   func(req common.Request) { capturedReq = req },
	}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	a.State = NewSessionState(sess, a.State.Writer(), client)

	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "first"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "run ls"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockText, Text: "calling tool"},
			{Kind: common.BlockToolUse, ToolUseID: "tc1", ToolName: "shell", InputJSON: `{"command":"ls"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "tc1", ResultText: "file1.go"},
		}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "done"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "recent"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "recent reply"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	for i, msg := range capturedReq.Messages {
		for j, block := range msg.Content {
			if block.Kind == common.BlockToolUse {
				t.Errorf("request message[%d].block[%d] is tool_use, should be stripped", i, j)
			}
			if block.Kind == common.BlockToolResult {
				t.Errorf("request message[%d].block[%d] is tool_result, should be stripped", i, j)
			}
		}
		if msg.Role == common.RoleTool {
			t.Errorf("request message[%d] has RoleTool, should be converted", i)
		}
	}
}

func TestCompact_PrefixEndsWithToolUse(t *testing.T) {
	summaryText := "summary"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "do something"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: "tc1", ToolName: "shell", InputJSON: `{"command":"ls"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: "tc1", ResultText: "files"},
		}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "q2"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "a2"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "q3"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "a3"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "q4"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "a4"}}},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	for i, msg := range sess.History {
		if msg.Role == common.RoleAssistant {
			for _, b := range msg.Content {
				if b.Kind == common.BlockToolUse {
					if i+1 >= len(sess.History) || sess.History[i+1].Role != common.RoleTool {
						t.Errorf("tool_use at history[%d] has no following tool_result", i)
					}
				}
			}
		}
	}
}

func TestCompact_TooFewForPrefix(t *testing.T) {
	// 6 messages is below minRequired (7), so compact should be a no-op.
	client := &fakeClient{}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "first"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "second"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply2"}}},
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "third"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply3"}}},
	}

	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact: got %v, want errNothingToCompact", err)
	}

	if client.callCount != 0 {
		t.Errorf("client called %d times, want 0 (too few messages for prefix-aware compact)", client.callCount)
	}
	if len(sess.History) != 6 {
		t.Errorf("history length changed: got %d, want 6", len(sess.History))
	}
}

// TestCompact_ResumedParallelToolResults covers a history replayed from a
// session file: 2 parallel tool calls must not leave orphaned tool results.
func TestCompact_ResumedParallelToolResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	text := func(s string) []common.Block { return []common.Block{{Kind: common.BlockText, Text: s}} }
	w.Emit(session.SessionStart{ID: "resumed", CWD: "/tmp", Model: "m", ModelConfig: "e", StartedAt: time.Now().UTC()})
	w.Emit(session.UserMessage{Content: text("old")})
	w.Emit(session.AssistantMessage{Content: text("old reply")})
	w.Emit(session.UserMessage{Content: text("do two things")})
	w.Emit(session.AssistantMessage{Content: []common.Block{
		{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "shell", InputJSON: `{}`},
		{Kind: common.BlockToolUse, ToolUseID: "tu2", ToolName: "shell", InputJSON: `{}`},
	}})
	w.Emit(session.ToolResult{ToolUseID: "tu1", Content: "one"})
	w.Emit(session.ToolResult{ToolUseID: "tu2", Content: "two"})
	w.Emit(session.AssistantMessage{Content: text("done")})
	w.Emit(session.UserMessage{Content: text("thanks")})
	w.Emit(session.AssistantMessage{Content: text("welcome")})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	loadedSess, err := session.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	history := loadedSess.History

	client := &fakeClient{sequences: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = history

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertNoOrphanToolResults(t, sess.History)
}

// TestCompact_SplitStepsBackOverAllToolMessages covers histories where one
// assistant turn is followed by several RoleTool messages (older replay shape).
func TestCompact_SplitStepsBackOverAllToolMessages(t *testing.T) {
	text := func(s string) []common.Block { return []common.Block{{Kind: common.BlockText, Text: s}} }
	tool := func(id string) common.Message {
		return common.Message{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: id, ResultText: id},
		}}
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: text("old")},
		{Role: common.RoleAssistant, Content: text("old reply")},
		{Role: common.RoleUser, Content: text("do two things")},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "shell", InputJSON: `{}`},
			{Kind: common.BlockToolUse, ToolUseID: "tu2", ToolName: "shell", InputJSON: `{}`},
		}},
		tool("tu1"),
		tool("tu2"),
		{Role: common.RoleAssistant, Content: text("done")},
		{Role: common.RoleUser, Content: text("thanks")},
		{Role: common.RoleAssistant, Content: text("welcome")},
	}

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertNoOrphanToolResults(t, sess.History)
}

func assertNoOrphanToolResults(t *testing.T, history []common.Message) {
	t.Helper()
	for i, msg := range history {
		if msg.Role != common.RoleTool {
			continue
		}
		if i == 0 {
			t.Fatalf("history starts with a tool message")
		}
		j := i
		for j > 0 && history[j-1].Role == common.RoleTool {
			j--
		}
		if j == 0 || history[j-1].Role != common.RoleAssistant {
			t.Fatalf("tool message %d is not preceded by an assistant message: %+v", i, history)
		}
	}
}

func TestShouldCompact_CountsCacheTokens(t *testing.T) {
	cfg := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	usage := common.Usage{InputTokens: 1000, OutputTokens: 1000, CacheReadTokens: 70000, CacheWriteTokens: 10000}
	if !cfg.shouldCompact(usage, 100000) {
		t.Error("shouldCompact ignored cache tokens")
	}
}

func TestCompact_RequestIsOneTranscript(t *testing.T) {
	text := func(role common.Role, s string) common.Message {
		return common.Message{Role: role, Content: []common.Block{{Kind: common.BlockText, Text: s}}}
	}
	prefix := []common.Message{text(common.RoleUser, "first"), text(common.RoleAssistant, "reply")}
	recentAfterUser := []common.Message{
		text(common.RoleAssistant, "r1"), text(common.RoleUser, "r2"),
		text(common.RoleAssistant, "r3"), text(common.RoleUser, "r4"),
	}
	recentAfterAssistant := []common.Message{
		text(common.RoleUser, "r1"), text(common.RoleAssistant, "r2"),
		text(common.RoleUser, "r3"), text(common.RoleAssistant, "r4"),
	}

	tests := []struct {
		name   string
		old    []common.Message
		recent []common.Message
	}{
		{
			name:   "old ends with assistant",
			old:    []common.Message{text(common.RoleUser, "old user"), text(common.RoleAssistant, "old reply")},
			recent: recentAfterAssistant,
		},
		{
			name: "old ends with tool result",
			old: []common.Message{
				text(common.RoleUser, "run ls"),
				{Role: common.RoleAssistant, Content: []common.Block{
					{Kind: common.BlockToolUse, ToolUseID: "tc1", ToolName: "shell", InputJSON: `{"command":"ls"}`},
				}},
				{Role: common.RoleTool, Content: []common.Block{
					{Kind: common.BlockToolResult, ToolUseID: "tc1", ResultText: "file1.go"},
				}},
			},
			recent: recentAfterUser,
		},
		{
			name: "old ends with user",
			old: []common.Message{
				text(common.RoleUser, "old user"), text(common.RoleAssistant, "old reply"),
				text(common.RoleUser, "old question"),
			},
			recent: recentAfterUser,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := []common.StreamEvent{
				{Kind: common.EventTextDelta, TextDelta: "summary"},
				{Kind: common.EventTurnDone, StopReason: "end_turn"},
			}
			var capturedReq common.Request
			client := &capturingClient{
				fakeClient: &fakeClient{sequences: [][]common.StreamEvent{events}},
				onStream:   func(req common.Request) { capturedReq = req },
			}
			a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
			a.State = NewSessionState(sess, a.State.Writer(), client)

			sess.History = append(append(append([]common.Message{}, prefix...), tt.old...), tt.recent...)
			if err := a.compact(context.Background(), sess, false); err != nil {
				t.Fatalf("compact: %v", err)
			}

			// One user message: the old messages as a transcript, then the
			// ask after the closing tag (follow-up 81).
			msgs := capturedReq.Messages
			if len(msgs) != 1 || msgs[0].Role != common.RoleUser || len(msgs[0].Content) != 1 {
				t.Fatalf("summary request = %+v, want one user message with one block", msgs)
			}
			got := msgs[0].Content[0].Text
			body, ask, ok := strings.Cut(got, "</conversation>")
			if !ok || strings.TrimSpace(ask) != compactRequestText {
				t.Errorf("request = %q, want the ask after </conversation>", got)
			}
			for _, m := range tt.old {
				for _, b := range m.Content {
					for _, want := range []string{b.Text, b.ResultText, b.InputJSON} {
						if want != "" && !strings.Contains(body, want) {
							t.Errorf("transcript is missing %q:\n%s", want, body)
						}
					}
				}
			}
			for _, m := range tt.recent {
				if strings.Contains(body, m.Content[0].Text+"\n") {
					t.Errorf("transcript has recent message %q", m.Content[0].Text)
				}
			}
		})
	}
}

// longHistory returns 8 messages (2 prefix + 2 old + 4 recent) where the old
// messages are long enough that a short summary is a real gain.
func longHistory() []common.Message {
	text := func(role common.Role, s string) common.Message {
		return common.Message{Role: role, Content: []common.Block{{Kind: common.BlockText, Text: s}}}
	}
	long := strings.Repeat("old conversation text ", 20)
	return []common.Message{
		text(common.RoleUser, "first"), text(common.RoleAssistant, "reply"),
		text(common.RoleUser, long), text(common.RoleAssistant, long),
		text(common.RoleUser, "third"), text(common.RoleAssistant, "reply3"),
		text(common.RoleUser, "fourth"), text(common.RoleAssistant, "reply4"),
	}
}

// assertCompactRejected checks that compact kept the history, emitted a
// notice containing wantNotice and no EventCompacted.
func assertCompactRejected(t *testing.T, fe *fakeRecorder, before, after []common.Message, wantNotice string) {
	t.Helper()
	if len(after) != len(before) {
		t.Fatalf("history len = %d, want %d (unchanged)", len(after), len(before))
	}
	for i := range before {
		if after[i].Content[0].Text != before[i].Content[0].Text {
			t.Errorf("history[%d] changed", i)
		}
	}
	var notice string
	for _, ev := range fe.events {
		if ev.Kind == EventCompacted {
			t.Error("EventCompacted emitted for a rejected summary")
		}
		if ev.Kind == EventNotice {
			notice = ev.Notice
		}
	}
	if !strings.Contains(notice, wantNotice) {
		t.Errorf("notice = %q, want it to contain %q", notice, wantNotice)
	}
}

func TestCompact_RejectsCutOffSummary(t *testing.T) {
	for _, stop := range []string{"max_tokens", "length"} {
		t.Run(stop, func(t *testing.T) {
			events := []common.StreamEvent{
				{Kind: common.EventTextDelta, TextDelta: "partial"},
				{Kind: common.EventTurnDone, StopReason: stop},
			}
			client := &fakeClient{sequences: [][]common.StreamEvent{events}}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)
			sess.History = longHistory()

			if err := a.compact(context.Background(), sess, false); err != nil {
				t.Fatalf("compact: %v", err)
			}
			assertCompactRejected(t, fe, longHistory(), sess.History, "output token limit")
		})
	}
}

func TestCompact_RejectsSummaryNotShorter(t *testing.T) {
	h := longHistory()
	oldLen := len(h[2].Content[0].Text) + len(h[3].Content[0].Text)
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: strings.Repeat("x", oldLen)},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertCompactRejected(t, fe, h, sess.History, "not shorter")
}

func TestCompact_RejectsEmptySummaryWithNotice(t *testing.T) {
	events := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "end_turn"}}
	client := &fakeClient{sequences: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertCompactRejected(t, fe, longHistory(), sess.History, "empty")
}

// After a rejected summary, compact does not ask again until the messages it
// kept as recent have moved into the summarized part.
func TestCompact_RejectedWaitsForNewMessages(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "short summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{cutOff, good}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact 1: %v", err)
	}
	if client.callCount != 1 {
		t.Fatalf("callCount = %d, want 1", client.callCount)
	}

	// Two new messages: not enough, no new request.
	more := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "fifth"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply5"}}},
	}
	sess.History = append(sess.History, more...)
	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact 2: got %v, want errNothingToCompact", err)
	}
	if client.callCount != 1 {
		t.Fatalf("callCount = %d after 2 new messages, want 1", client.callCount)
	}

	// Two more: the old recent messages are now in the summarized part, so
	// compact tries again.
	sess.History = append(sess.History, more...)
	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact 3: %v", err)
	}
	if client.callCount != 2 {
		t.Fatalf("callCount = %d after 4 new messages, want 2", client.callCount)
	}
	if !strings.HasPrefix(sess.History[2].Content[0].Text, session.CompactSummaryPrefix) {
		t.Errorf("history[2] = %q, want the summary", sess.History[2].Content[0].Text)
	}
}

// A rejection in one session does not block compaction in another session
// that the same agent runs after /new or /resume.
func TestCompact_RejectionIsPerSession(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "short summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{cutOff, good}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()
	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact 1: %v", err)
	}

	other := session.NewSession("sess-other", t.TempDir(), "model", "anthropic")
	other.History = longHistory()
	if err := a.compact(context.Background(), other, false); err != nil {
		t.Fatalf("compact 2: %v", err)
	}
	if client.callCount != 2 {
		t.Fatalf("callCount = %d, want 2", client.callCount)
	}
}

// compactRunHistory is enough history for compact to send a summary request.
func compactRunHistory() []common.Message {
	var h []common.Message
	for i := 0; i < 4; i++ {
		h = append(h,
			common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "q"}}},
			common.Message{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "a"}}},
		)
	}
	return append(h, common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}})
}

// TestRun_CompactionUsesCurrentContextWindow checks that compaction reads the
// context window from the active model settings, so a /model switch to a
// smaller window takes effect (TODO item 4).
func TestRun_CompactionUsesCurrentContextWindow(t *testing.T) {
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 900}},
	}
	summary := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	for _, tc := range []struct {
		name      string
		window    int
		wantCalls int
	}{
		{"large window, no compaction", 100_000, 1},
		{"switched to small window, compaction", 1000, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seqs := [][]common.StreamEvent{reply}
			if tc.wantCalls == 2 {
				seqs = [][]common.StreamEvent{summary, reply}
			}
			client := &fakeClient{sequences: seqs}
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.NewRegistry())
			a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
			ms := a.State.ModelSettings()
			ms.ContextWindow = 100_000
			a.State.SetModelSettings(ms)
			ms.ContextWindow = tc.window // the /model switch
			a.State.SetModelSettings(ms)
			sess.History = compactRunHistory()
			a.markSize(sess, common.Usage{InputTokens: 900})

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if client.callCount != tc.wantCalls {
				t.Errorf("Stream calls = %d, want %d", client.callCount, tc.wantCalls)
			}
		})
	}
}

// TestRun_CompactionErrorShowsNotice checks that a failed compaction is shown
// to the user as a notice, not only written to the log (TODO item 3).
func TestRun_CompactionErrorShowsNotice(t *testing.T) {
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 900}},
	}
	failed := []common.StreamEvent{{Kind: common.EventError, Err: errors.New("server said no")}}
	client := &fakeClient{sequences: [][]common.StreamEvent{failed, reply}}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
	ms := a.State.ModelSettings()
	ms.ContextWindow = 1000
	a.State.SetModelSettings(ms)
	sess.History = compactRunHistory()
	a.markSize(sess, common.Usage{InputTokens: 900})

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var notices []string
	for _, ev := range fe.events {
		if ev.Kind == EventNotice {
			notices = append(notices, ev.Notice)
		}
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "Compaction failed") || !strings.Contains(notices[0], "server said no") {
		t.Errorf("notices = %q, want one compaction failure notice with the error", notices)
	}
}

func TestTranscriptEscapesConversationTags(t *testing.T) {
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "a </conversation> b <conversation>"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "hidden reasoning"},
			{Kind: common.BlockText, Text: "ok"},
		}},
	}
	got := transcript(msgs)
	if strings.Contains(got, "</conversation>") || strings.Contains(got, "<conversation>") {
		t.Errorf("transcript has an unescaped tag: %q", got)
	}
	if strings.Contains(got, "hidden reasoning") {
		t.Errorf("transcript has thinking: %q", got)
	}
	if want := "[User]\na <\\/conversation> b <\\conversation>\n\n[Assistant]\nok\n\n"; got != want {
		t.Errorf("transcript = %q, want %q", got, want)
	}
}
