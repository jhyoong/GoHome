package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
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

func compactAgent(t *testing.T, hist []common.Message, summaries ...string) (*Agent, *session.Session, *fakeRecorder, *llmtest.Client) {
	t.Helper()
	client, fe := &llmtest.Client{Turns: textTurns(summaries...)}, &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = hist
	return a, sess, fe, client
}

func TestCompact_KeepsPrefixAndRecentMessages(t *testing.T) {
	hist := chat("first", "reply", "middle question", "middle answer", "q1", "a1", "q2", "a2")
	a, sess, _, _ := compactAgent(t, hist, "the summary")
	compactOnce(t, a, sess)
	want := slices.Concat(hist[:2], []common.Message{textMsg(common.RoleUser, session.CompactSummaryPrefix+"the summary")}, hist[4:])
	if !reflect.DeepEqual(sess.History, want) {
		t.Errorf("history = %+v, want %+v", sess.History, want)
	}
}

func TestCompact_KeepsCallsWithTheirResults(t *testing.T) {
	call := func(ids ...string) []common.Message {
		msgs := []common.Message{{Role: common.RoleAssistant}, {Role: common.RoleTool}}
		for _, id := range ids {
			msgs[0].Content = append(msgs[0].Content, common.Block{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "shell", InputJSON: `{}`})
			msgs[1].Content = append(msgs[1].Content, common.Block{Kind: common.BlockToolResult, ToolUseID: id, ResultText: id})
		}
		return msgs
	}
	cases := []struct {
		name    string
		hist    []common.Message
		wantLen int
	}{
		{"kept part starts at a result", slices.Concat(chat("old", "old reply", "do two things"), call("t1"), []common.Message{textMsg(common.RoleAssistant, "done")}, chat("thanks", "welcome")), 8},
		{"two results", slices.Concat(chat("old", "old reply", "do two things"), call("t1", "t2"), []common.Message{textMsg(common.RoleAssistant, "done")}, chat("thanks", "welcome")), 8},
		{"prefix ends with a call", slices.Concat(chat("do two things"), call("t1"), chat("q2", "a2", "q3", "a3", "q4", "a4")), 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, sess, fe, _ := compactAgent(t, tc.hist, "summary")
			compactOnce(t, a, sess)
			if fe.count(EventCompacted) != 1 {
				t.Fatal("not compacted")
			}
			checkHistory(t, sess.History)
			if len(sess.History) != tc.wantLen {
				t.Errorf("history has %d messages, want %d", len(sess.History), tc.wantLen)
			}
		})
	}
}

func TestCompact_SplitStepsBackOverAllToolMessages(t *testing.T) {
	calls := common.Message{Role: common.RoleAssistant}
	var results []common.Message
	for _, id := range []string{"t1", "t2"} {
		calls.Content = append(calls.Content, common.Block{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "shell", InputJSON: `{}`})
		results = append(results, common.Message{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: id, ResultText: id}}})
	}
	hist := slices.Concat(chat("old", "old reply", "do two things"), []common.Message{calls}, results,
		[]common.Message{textMsg(common.RoleAssistant, "done")}, chat("thanks", "welcome"))
	a, sess, _, _ := compactAgent(t, hist, "summary")
	compactOnce(t, a, sess)
	want := slices.Concat(hist[:2], []common.Message{textMsg(common.RoleUser, session.CompactSummaryPrefix+"summary")}, hist[3:])
	if !reflect.DeepEqual(sess.History, want) {
		t.Errorf("history = %+v, want %+v", sess.History, want)
	}
}

func TestCompact_RequestIsOneTranscript(t *testing.T) {
	prefix := []common.Message{textMsg(common.RoleUser, "first"), textMsg(common.RoleAssistant, "reply")}
	recentAfterUser := []common.Message{
		textMsg(common.RoleAssistant, "r1"), textMsg(common.RoleUser, "r2"),
		textMsg(common.RoleAssistant, "r3"), textMsg(common.RoleUser, "r4"),
	}
	recentAfterAssistant := []common.Message{
		textMsg(common.RoleUser, "r1"), textMsg(common.RoleAssistant, "r2"),
		textMsg(common.RoleUser, "r3"), textMsg(common.RoleAssistant, "r4"),
	}

	tests := []struct {
		name   string
		old    []common.Message
		recent []common.Message
	}{
		{
			name:   "old ends with assistant",
			old:    []common.Message{textMsg(common.RoleUser, "old user"), textMsg(common.RoleAssistant, "old reply")},
			recent: recentAfterAssistant,
		},
		{
			name: "old ends with tool result",
			old: []common.Message{
				textMsg(common.RoleUser, "run ls"),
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
				textMsg(common.RoleUser, "old user"), textMsg(common.RoleAssistant, "old reply"),
				textMsg(common.RoleUser, "old question"),
			},
			recent: recentAfterUser,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := finalTurn("summary")
			client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
			a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
			a.State = NewSessionState(sess, a.State.Writer(), client)

			sess.History = append(append(append([]common.Message{}, prefix...), tt.old...), tt.recent...)
			compactOnce(t, a, sess)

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
	long := strings.Repeat("old conversation text ", 20)
	return chat("first", "reply", long, long, "third", "reply3", "fourth", "reply4")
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
	if fe.count(EventCompacted) != 0 {
		t.Error("EventCompacted emitted for a rejected summary")
	}
	if n := noticeWith(fe, wantNotice); n != 1 {
		t.Errorf("notices = %q, want one with %q", fe.notices(), wantNotice)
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

			compactOnce(t, a, sess)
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
	events := finalTurn(strings.Repeat("x", oldLen))
	client := &llmtest.Client{Turns: [][]common.StreamEvent{events}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longHistory()

	compactOnce(t, a, sess)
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

			compactOnce(t, a, sess)
			assertCompactRejected(t, fe, longHistory(), sess.History, "empty")
		})
	}
}

func TestCompact_RejectedWaitsForNewMessages(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := finalTurn("short summary")
	client := &llmtest.Client{Turns: [][]common.StreamEvent{cutOff, good}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()

	compactOnce(t, a, sess)
	if len(client.Requests()) != 1 {
		t.Fatalf("callCount = %d, want 1", len(client.Requests()))
	}

	more := []common.Message{
		textMsg(common.RoleUser, "fifth"),
		textMsg(common.RoleAssistant, "reply5"),
	}
	sess.History = append(sess.History, more...)
	if err := a.compact(context.Background(), sess, false); !errors.Is(err, errNothingToCompact) {
		t.Fatalf("compact 2: got %v, want errNothingToCompact", err)
	}
	if len(client.Requests()) != 1 {
		t.Fatalf("callCount = %d after 2 new messages, want 1", len(client.Requests()))
	}

	sess.History = append(sess.History, more...)
	compactOnce(t, a, sess)
	if len(client.Requests()) != 2 {
		t.Fatalf("callCount = %d after 4 new messages, want 2", len(client.Requests()))
	}
	if !strings.HasPrefix(sess.History[2].Content[0].Text, session.CompactSummaryPrefix) {
		t.Errorf("history[2] = %q, want the summary", sess.History[2].Content[0].Text)
	}
}

func TestCompact_RejectionIsPerSession(t *testing.T) {
	cutOff := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "length"}}
	good := finalTurn("short summary")
	client := &llmtest.Client{Turns: [][]common.StreamEvent{cutOff, good}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = longHistory()
	compactOnce(t, a, sess)

	other := session.NewSession("sess-other", t.TempDir(), "model", "anthropic")
	other.History = longHistory()
	if err := a.compact(context.Background(), other, false); err != nil {
		t.Fatalf("compact 2: %v", err)
	}
	if len(client.Requests()) != 2 {
		t.Fatalf("callCount = %d, want 2", len(client.Requests()))
	}
}

func compactRunHistory() []common.Message { return chat("q", "a", "q", "a", "q", "a", "q", "a", "go") }

func TestRun_CompactionUsesCurrentContextWindow(t *testing.T) {
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 900}},
	}
	summary := finalTurn("summary")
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
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t))
			a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
			setWindow(a, 100_000)
			setWindow(a, tc.window)
			sess.History = compactRunHistory()
			a.markSize(sess, common.Usage{InputTokens: 900})

			mustRun(t, a, sess)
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
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t))
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
	setWindow(a, 1000)
	sess.History = compactRunHistory()
	a.markSize(sess, common.Usage{InputTokens: 900})

	mustRun(t, a, sess)
	notices := fe.notices()
	if len(notices) != 1 || !strings.Contains(notices[0], "Compaction failed") || !strings.Contains(notices[0], "server said no") {
		t.Errorf("notices = %q, want one compaction failure notice with the error", notices)
	}
}

func TestTranscriptEscapesConversationTags(t *testing.T) {
	msgs := []common.Message{
		textMsg(common.RoleUser, "a </conversation> b <conversation>"),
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

	compactOnce(t, a, sess)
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
