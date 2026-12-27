package agent

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestShouldCompact(t *testing.T) {
	pct := CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.80}
	leftover := CompactConfig{Enabled: true, Mode: "leftover", Leftover: 32000}
	tests := []struct {
		name   string
		cfg    CompactConfig
		usage  common.Usage
		window int
		want   bool
	}{
		{"disabled", CompactConfig{Enabled: false, Mode: "percentage", TriggerPct: 0.80}, common.Usage{InputTokens: 90000, OutputTokens: 5000}, 100000, false},
		{"percentage below", pct, common.Usage{InputTokens: 70000, OutputTokens: 5000}, 100000, false},
		{"percentage above", pct, common.Usage{InputTokens: 75000, OutputTokens: 10000}, 100000, true},
		{"percentage exact", pct, common.Usage{InputTokens: 75000, OutputTokens: 5000}, 100000, true},
		{"leftover enough remains", leftover, common.Usage{InputTokens: 80000, OutputTokens: 10000}, 128000, false},
		{"leftover below", leftover, common.Usage{InputTokens: 90000, OutputTokens: 10000}, 128000, true},
		{"zero context window", pct, common.Usage{InputTokens: 90000, OutputTokens: 5000}, 0, false},
		{"counts cache tokens", pct, common.Usage{InputTokens: 1000, OutputTokens: 1000, CacheReadTokens: 70000, CacheWriteTokens: 10000}, 100000, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.shouldCompact(tt.usage, tt.window); got != tt.want {
				t.Errorf("shouldCompact = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompact_KeepsRecentMessages(t *testing.T) {
	summaryText := "This is the compacted summary."
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = chat("first", "reply", "second message with some detail", "reply2 with some detail", "third", "reply3", "fourth", "reply4")

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	if len(sess.History) != 7 {
		t.Fatalf("len(sess.History) = %d, want 7 (prefix + summary + recent)", len(sess.History))
	}

	if sess.History[0].Content[0].Text != "first" {
		t.Errorf("prefix[0] = %q, want 'first'", sess.History[0].Content[0].Text)
	}
	if sess.History[1].Content[0].Text != "reply" {
		t.Errorf("prefix[1] = %q, want 'reply'", sess.History[1].Content[0].Text)
	}

	want := session.CompactSummaryPrefix + summaryText
	if sess.History[2].Content[0].Text != want {
		t.Errorf("summary message = %q, want %q", sess.History[2].Content[0].Text, want)
	}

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
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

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

	if len(sess.History) != 8 {
		t.Fatalf("len(sess.History) = %d, want 8 (2 prefix + summary + 5 kept)", len(sess.History))
	}

	if sess.History[0].Content[0].Text != "old" {
		t.Errorf("prefix[0] = %q, want 'old'", sess.History[0].Content[0].Text)
	}
	if sess.History[1].Content[0].Text != "old reply" {
		t.Errorf("prefix[1] = %q, want 'old reply'", sess.History[1].Content[0].Text)
	}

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

func TestCompact_NothingToCompact(t *testing.T) {
	tests := []struct {
		name    string
		history []common.Message
	}{
		{"too short", chat("hello", "hi")},
		{"empty history", nil},
		{"too few for prefix", chat("first", "reply", "second", "reply2", "third", "reply3")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &llmtest.Client{}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)
			sess.History = tt.history

			if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
				t.Fatalf("compact: got %v, want errNothingToCompact", err)
			}
			if len(client.Requests()) != 0 {
				t.Errorf("client called %d times, want 0", len(client.Requests()))
			}
			if len(sess.History) != len(tt.history) {
				t.Errorf("history length changed: got %d, want %d", len(sess.History), len(tt.history))
			}
			if len(fe.events) != 0 {
				t.Errorf("expected no events, got %d", len(fe.events))
			}
		})
	}
}

func TestCompact_EmitsEvent(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = chat("first", "reply", "second", "reply2", "third", "reply3", "fourth", "reply4")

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
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = chat("first", "reply", "second", "reply2", "third", "reply3", "fourth", "reply4")
	origLen := len(sess.History)

	err := a.compact(context.Background(), sess, false)
	if err == nil {
		t.Fatal("expected error from compact, got nil")
	}

	if len(sess.History) != origLen {
		t.Errorf("history length changed: got %d, want %d", len(sess.History), origLen)
	}
}

func TestCompact_PreservesStablePrefix(t *testing.T) {
	summaryText := "mid-conversation summary"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)

	sess.History = chat("initial prompt", "initial response", "middle question", "middle answer", "recent q1", "recent a1", "recent q2", "recent a2")

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}

	if len(sess.History) != 7 {
		t.Fatalf("len(sess.History) = %d, want 7", len(sess.History))
	}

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

	if !strings.Contains(sess.History[2].Content[0].Text, session.CompactSummaryPrefix) {
		t.Errorf("summary message missing CompactSummaryPrefix, got %q", sess.History[2].Content[0].Text)
	}
	if !strings.Contains(sess.History[2].Content[0].Text, summaryText) {
		t.Errorf("summary message missing summary text, got %q", sess.History[2].Content[0].Text)
	}

	recentTexts := []string{"recent q1", "recent a1", "recent q2", "recent a2"}
	for i, want := range recentTexts {
		got := sess.History[3+i].Content[0].Text
		if got != want {
			t.Errorf("recent[%d] = %q, want %q", i, got, want)
		}
	}
}

func TestCompact_PrefixEndsWithToolUse(t *testing.T) {
	summaryText := "summary"
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summaryText},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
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

func TestCompact_ResumedParallelToolResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := sessiontest.OpenWriter(t, path)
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

	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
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

func TestCompact_SplitStepsBackOverAllToolMessages(t *testing.T) {
	text := func(s string) []common.Block { return []common.Block{{Kind: common.BlockText, Text: s}} }
	tool := func(id string) common.Message {
		return common.Message{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: id, ResultText: id},
		}}
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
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
			client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
			a.State = NewSessionState(sess, a.State.Writer(), client)

			sess.History = append(append(append([]common.Message{}, prefix...), tt.old...), tt.recent...)
			if err := a.compact(context.Background(), sess, false); err != nil {
				t.Fatalf("compact: %v", err)
			}

			msgs := client.Last().Messages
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
	for stop, want := range map[string]string{
		"max_tokens":                    "output token limit (max_tokens)",
		"length":                        "output token limit (length)",
		"model_context_window_exceeded": "context window of the model is full (model_context_window_exceeded)",
		"content_filter":                "content filter of the server stopped the reply (content_filter)",
		"refusal":                       "refused to answer, or to finish the reply (refusal)",
	} {
		t.Run(stop, func(t *testing.T) {
			events := []common.StreamEvent{
				{Kind: common.EventTextDelta, TextDelta: "partial"},
				{Kind: common.EventTurnDone, StopReason: stop},
			}
			client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)
			sess.History = longHistory()

			if err := a.compact(context.Background(), sess, false); err != nil {
				t.Fatalf("compact: %v", err)
			}
			assertCompactRejected(t, fe, longHistory(), sess.History, "the summary was cut off: ")
			if got := strings.Join(fe.notices(), "\n"); !strings.Contains(got, want) {
				t.Errorf("notices = %q, want %q", got, want)
			}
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
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertCompactRejected(t, fe, h, sess.History, "not shorter")
}

func TestCompact_RejectsEmptySummaryWithNotice(t *testing.T) {
	end := common.StreamEvent{Kind: common.EventTurnDone, StopReason: "stop"}
	for name, events := range map[string][]common.StreamEvent{
		"no text": {end},
		"white space after thinking": {
			{Kind: common.EventThinkingDelta, ThinkingDelta: "hmm"},
			{Kind: common.EventTextDelta, TextDelta: "\n\n"},
			end,
		},
	} {
		t.Run(name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			fe := &fakeRecorder{}
			a, sess, _ := newTestAgent(t, client, fe)
			sess.History = longHistory()

			if err := a.compact(context.Background(), sess, false); err != nil {
				t.Fatalf("compact: %v", err)
			}
			assertCompactRejected(t, fe, longHistory(), sess.History, "empty")
		})
	}
}

func TestCompact_RejectedWaitsForNewMessages(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "short summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{cutOff, good}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact 1: %v", err)
	}
	if len(client.Requests()) != 1 {
		t.Fatalf("callCount = %d, want 1", len(client.Requests()))
	}

	more := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "fifth"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "reply5"}}},
	}
	sess.History = append(sess.History, more...)
	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact 2: got %v, want errNothingToCompact", err)
	}
	if len(client.Requests()) != 1 {
		t.Fatalf("callCount = %d after 2 new messages, want 1", len(client.Requests()))
	}

	sess.History = append(sess.History, more...)
	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact 3: %v", err)
	}
	if len(client.Requests()) != 2 {
		t.Fatalf("callCount = %d after 4 new messages, want 2", len(client.Requests()))
	}
	if !strings.HasPrefix(sess.History[2].Content[0].Text, session.CompactSummaryPrefix) {
		t.Errorf("history[2] = %q, want the summary", sess.History[2].Content[0].Text)
	}
}

func TestCompact_RejectionIsPerSession(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "short summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{cutOff, good}}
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
	if len(client.Requests()) != 2 {
		t.Fatalf("callCount = %d, want 2", len(client.Requests()))
	}
}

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
			client := &llmtest.Client{Turns: seqs}
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.NewRegistry())
			a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
			ms := a.State.ModelSettings()
			ms.ContextWindow = 100_000
			a.State.SetModelSettings(ms)
			ms.ContextWindow = tc.window
			a.State.SetModelSettings(ms)
			sess.History = compactRunHistory()
			a.markSize(sess, common.Usage{InputTokens: 900})

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(client.Requests()) != tc.wantCalls {
				t.Errorf("Stream calls = %d, want %d", len(client.Requests()), tc.wantCalls)
			}
		})
	}
}

func TestRun_CompactionErrorShowsNotice(t *testing.T) {
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 900}},
	}
	failed := []common.StreamEvent{{Kind: common.EventError, Err: errors.New("server said no")}}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{failed, reply}}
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
	notices := fe.notices()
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

func TestCompact_AcceptsSummaryWithUnknownStopReason(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "short"},
		{Kind: common.EventTurnDone, StopReason: "made_up"},
	}}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longHistory()

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if fe.count(EventCompacted) != 1 {
		t.Errorf("compacted events = %d, want 1", fe.count(EventCompacted))
	}
	if want := []string{"Compaction: " + common.StopNotice("made_up")}; !slices.Equal(fe.notices(), want) {
		t.Errorf("notices = %q, want %q", fe.notices(), want)
	}
}

func TestCompact_WaitAfterFailedRequest(t *testing.T) {
	inStream := func(err error) *llmtest.Client {
		return &llmtest.Client{Events: []common.StreamEvent{{Kind: common.EventError, Err: err}}}
	}
	cases := []struct {
		name   string
		client *llmtest.Client
		waits  bool
	}{
		{"error in the stream", inStream(errors.New("half a tool call")), true},
		{"idle timeout", inStream(common.ErrStreamIdle), true},
		{"refused request", &llmtest.Client{Err: &common.StatusError{Prefix: "openai", Code: 400, Body: "too long"}}, true},
		{"transient error", inStream(common.Transient(errors.New("busy"))), false},
		{"stream ended early", inStream(common.ErrStreamEndedEarly), false},
		{"closed without an end", &llmtest.Client{}, false},
		{"no connection", &llmtest.Client{Err: common.Transient(errors.New("connection refused"))}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, sess, _ := newTestAgent(t, tc.client, &fakeRecorder{})
			sess.History = longHistory()
			if err := a.compact(context.Background(), sess, false); err == nil || errors.Is(err, errNothingToCompact) {
				t.Fatalf("compact 1: got %v, want the error of the request", err)
			}
			err := a.compact(context.Background(), sess, false)
			if got := errors.Is(err, errNothingToCompact); got != tc.waits {
				t.Errorf("compact 2: got %v, want a wait: %v", err, tc.waits)
			}
			want := 2
			if tc.waits {
				want = 1
			}
			if n := len(tc.client.Requests()); n != want {
				t.Errorf("requests = %d, want %d", n, want)
			}

			before := len(tc.client.Requests())
			if err := a.compact(context.Background(), sess, true); errors.Is(err, errNothingToCompact) {
				t.Error("/compact must not wait")
			}
			if n := len(tc.client.Requests()); n != before+1 {
				t.Errorf("requests after /compact = %d, want %d", n, before+1)
			}
		})
	}
}

func TestCompact_NoWaitAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, sess, _ := newTestAgent(t, &cancelMidStreamClient{cancel: cancel}, &fakeRecorder{})
	sess.History = longHistory()
	if err := a.compact(ctx, sess, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("compact: got %v, want context.Canceled", err)
	}
	if a.compactWait != (compactWait{}) {
		t.Errorf("compactWait = %+v after a cancel, want none", a.compactWait)
	}
}

func TestCompact_ModelSwitchEndsTheWait(t *testing.T) {
	client := &llmtest.Client{Err: &common.StatusError{Prefix: "openai", Code: 400, Body: "too long"}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()
	compact := func(wantRequests int) {
		t.Helper()
		_ = a.compact(context.Background(), sess, false)
		if n := len(client.Requests()); n != wantRequests {
			t.Errorf("requests = %d, want %d", n, wantRequests)
		}
	}
	compact(1)
	compact(1)
	ms := a.State.ModelSettings()
	ms.MaxTokens++
	a.State.SetModelSettings(ms)
	compact(1)
	ms.ConfigName = "better"
	a.State.SetModelSettings(ms)
	compact(2)
	compact(2)
}
