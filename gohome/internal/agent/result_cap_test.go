package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type respondClient struct {
	respond  func(common.Request) []common.StreamEvent
	requests []common.Request
}

func (c *respondClient) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	c.requests = append(c.requests, req)
	return (&llmtest.Client{Events: c.respond(req)}).Stream(ctx, req)
}

func numberedLines(bytes int) string {
	var sb strings.Builder
	for i := 1; sb.Len() < bytes; i++ {
		fmt.Fprintf(&sb, "%d\tsome text of a file\n", i)
	}
	return sb.String()[:bytes]
}

func setWindow(a *Agent, tokens int) {
	ms := a.State.ModelSettings()
	ms.ContextWindow = tokens
	a.State.SetModelSettings(ms)
}

func resultBlock(text string) common.Block {
	return common.Block{Kind: common.BlockToolResult, ResultText: text}
}

func toolMessages(msgs []common.Message) []common.Message {
	var out []common.Message
	for _, m := range msgs {
		if m.Role == common.RoleTool {
			out = append(out, m)
		}
	}
	return out
}

func TestResultLimit(t *testing.T) {
	const fullRead = 100 * 1024
	for _, tc := range []struct {
		window, tokens, bytes int
		fullReadFits          bool
	}{
		{12_000, 3_000, 7_500, false},
		{32_000, 8_000, 20_000, false},
		{128_000, 32_000, 80_000, false},
		{200_000, 50_000, 125_000, true},
		{1_000_000, 250_000, 625_000, true},
	} {
		if got := resultLimit(tc.window); got != tc.tokens || resultBytes(got) != tc.bytes {
			t.Errorf("window %d: limit = %d tokens, %d bytes, want %d and %d", tc.window, got, resultBytes(got), tc.tokens, tc.bytes)
		}
		got := capResult("read", tools.Result{Content: numberedLines(fullRead)}, nil, tc.window)
		if fits := len(got.Content) == fullRead; fits != tc.fullReadFits {
			t.Errorf("window %d: a full read fits = %v, want %v", tc.window, fits, tc.fullReadFits)
		}
	}
}

func TestRun_LargeResultsStayInTheWindow(t *testing.T) {
	const rounds = 8
	for _, window := range []int{12_000, 32_000, 128_000, 200_000} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			var turns [][]common.StreamEvent
			for r := range rounds {
				turns = append(turns, toolTurn("", fmt.Sprintf("big:%da", r), fmt.Sprintf("big:%db", r), fmt.Sprintf("big:%dc", r)))
			}
			n := 0
			client := &respondClient{respond: func(req common.Request) []common.StreamEvent {
				if len(req.Tools) == 0 {
					return finalTurn("summary")
				}
				if n == len(turns) {
					return finalTurn("done")
				}
				n++
				return turns[n-1]
			}}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "big", content: numberedLines(60 * 1024)})
			fe := &fakeRecorder{}
			a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)
			a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.8}
			setWindow(a, window)
			a.AddUserMessage(sess, UserInput{Text: "go"})

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if fe.count(EventCompacted) == 0 {
				t.Error("no compaction, so the test does not cover the kept messages")
			}
			limit := resultLimit(window) + 2*resultTokens(minResultBytes)
			for i, req := range client.requests {
				if got := len(req.System)/bytesPerToken + messageTokens(req.Messages...); got > window {
					t.Errorf("request %d is about %d tokens, the window is %d", i, got, window)
				}
				for _, m := range toolMessages(req.Messages) {
					if got := messageTokens(m); got > limit {
						t.Errorf("request %d has a group of %d tokens, the limit is %d", i, got, limit)
					}
				}
			}
		})
	}
}

func TestCapResult_InOrderWithAFloor(t *testing.T) {
	const window = 128_000
	big := numberedLines(60_000)
	var group []common.Block
	for range 4 {
		res := capResult("read", tools.Result{Content: big}, group, window)
		group = append(group, resultBlock(res.Content))
	}
	if group[0].ResultText != big {
		t.Error("the first result fits but was cut")
	}
	if n := len(group[1].ResultText); n < 19_000 || n > 20_000 {
		t.Errorf("second result has %d bytes, want what is left (20,000)", n)
	}
	for i, b := range group[2:] {
		if n := len(b.ResultText); n < 500 || n > minResultBytes {
			t.Errorf("result %d has %d bytes, want a short part of at most %d", i+2, n, minResultBytes)
		}
	}

	short := tools.Result{Content: strings.Repeat("e", minResultBytes), IsError: true}
	if got := capResult("shell", short, group, window); got.Content != short.Content {
		t.Error("a short error result was cut")
	}
}

func TestCapResult_Note(t *testing.T) {
	text := numberedLines(98_000)
	got := capResult("read", tools.Result{Content: text}, nil, 128_000).Content
	head, note, ok := strings.Cut(got, "\n[Cut: ")
	if !ok || !strings.HasPrefix(text, head+"\n") {
		t.Fatalf("result is not a start of the text up to a line end, then the note: %q", got[len(got)-300:])
	}
	want := fmt.Sprintf("%d of 98000 bytes shown. The results of one reply together are limited to 80000 bytes with this context window. Call the tool again, alone or for a smaller part.]", len(head))
	if note != want {
		t.Errorf("note = %q\nwant   %q", note, want)
	}
	if len(got) > 80_000 {
		t.Errorf("result has %d bytes with its note, want at most 80,000", len(got))
	}
}

func TestCapResult_KeepsTheEnd(t *testing.T) {
	const window = 12_000
	for _, tool := range []string{"shell", "subagent"} {
		text := "[exit code 1]\n" + numberedLines(50_000) + "\nLAST LINE"
		got := capResult(tool, tools.Result{Content: text}, nil, window).Content
		if !strings.HasPrefix(got, "[exit code 1]\n") || !strings.HasSuffix(got, "\nLAST LINE") || !strings.Contains(got, "\n[Cut: ") {
			t.Errorf("%s: want the start, the note and the end, got %q ... %q", tool, got[:40], got[len(got)-40:])
		}
		if len(got) > resultBytes(resultLimit(window)) {
			t.Errorf("%s: %d bytes is over the limit", tool, len(got))
		}
	}
}

func TestCapResult_UTF8(t *testing.T) {
	for _, tool := range []string{"read", "shell"} {
		for shift := range 4 {
			text := strings.Repeat("a", shift) + strings.Repeat("\U0001f600", 5000)
			got := capResult(tool, tools.Result{Content: text}, nil, 12_000).Content
			if len(got) >= len(text) || !utf8.ValidString(got) {
				t.Errorf("%s, shift %d: %d bytes, valid = %v", tool, shift, len(got), utf8.ValidString(got))
			}
		}
	}
}

func TestCapResult_NotCut(t *testing.T) {
	long := strings.Repeat("w", 50_000)
	for _, tc := range []struct {
		name, tool, text string
		window           int
	}{
		{"no window", "read", long, 0},
		{"negative window", "read", long, -1},
		{"answers of the user", "question", long, 12_000},
		{"deny message of the user", "shell", steerDeniedPrefix + long, 12_000},
	} {
		if got := capResult(tc.tool, tools.Result{Content: tc.text}, nil, tc.window).Content; got != tc.text {
			t.Errorf("%s: cut to %d bytes", tc.name, len(got))
		}
	}
}

func TestCapResult_ImagesUseTheLimit(t *testing.T) {
	img := common.ImageRef{Width: 1500, Height: 1000}
	res := tools.Result{Content: numberedLines(7_000), Images: []common.ImageRef{img}}
	got := capResult("read", res, nil, 12_000)
	if len(got.Images) != 1 {
		t.Fatalf("images = %d, want 1", len(got.Images))
	}
	if limit := resultBytes(3_000 - img.Tokens()); len(got.Content) > limit {
		t.Errorf("text has %d bytes, want at most %d next to the image", len(got.Content), limit)
	}
}

func TestRun_CutResultIsTheSameEverywhere(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "big:t1"), finalTurn("done")}}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "big", content: numberedLines(50_000)})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)
	setWindow(a, 12_000)
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatal(err)
	}

	inHistory := toolResultText(sess.History, "t1")
	if !strings.Contains(inHistory, "[Cut: ") {
		t.Fatalf("result was not cut: %d bytes", len(inHistory))
	}
	if ev, ok := fe.first(EventToolResult); !ok || ev.Result.Content != inHistory {
		t.Error("the tool_result event has another text than the history")
	}
	w := a.State.Writer()
	saved := ""
	for _, line := range readJSONLEvents(t, w, filepath.Join(sess.CWD(), "session.jsonl")) {
		if jsonString(line, "type") == "tool_result" {
			saved = jsonString(line, "content")
		}
	}
	if saved != inHistory {
		t.Error("the session file has another text than the history")
	}
}

func TestResumeParked_EarlierResultsUseTheLimit(t *testing.T) {
	const window = 12_000
	r := newParkRig(t)
	big := &fakeTool{name: "fake", content: numberedLines(6_000)}
	start := func(ap *approver, turns ...[]common.StreamEvent) *parkProc {
		p := r.start(ap, turns...)
		p.a.Tools = tools.NewRegistry()
		p.a.Tools.Register(big)
		setWindow(p.a, window)
		return p
	}

	p := start(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2"))
	if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, tools.ErrParked) {
		t.Fatalf("Run = %v, want parked", err)
	}
	r.stop(p)

	p = start(&approver{}, finalTurn("done"))
	p.resume(t)
	group := toolMessages(p.sess.History)
	if len(group) != 1 || len(group[0].Content) != 2 {
		t.Fatalf("tool messages = %+v, want one with two results", group)
	}
	if first := group[0].Content[0].ResultText; first != big.content {
		t.Error("the result from before the park changed")
	}
	if n := len(group[0].Content[1].ResultText); n > 1_500 {
		t.Errorf("the resumed result has %d bytes, want at most the 1,500 that are left", n)
	}
}

func TestSpawn_ChildResultsAreCut(t *testing.T) {
	fe := &fakeRecorder{}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "big:t1"), finalTurn("done")}}
	a := spawnAgentWith(t, client, fe, compileYoloGuard(t))
	a.Tools.Register(&fakeTool{name: "big", content: numberedLines(50_000)})
	setWindow(a, 12_000)
	if _, isError, err := a.Spawn(context.Background(), "task", "", ""); isError || err != nil {
		t.Fatalf("Spawn: isError %v, err %v", isError, err)
	}
	reqs := client.Requests()
	if got := toolResultText(reqs[len(reqs)-1].Messages, "t1"); !strings.Contains(got, "[Cut: ") {
		t.Errorf("the child got %d bytes without a cut", len(got))
	}
}

func TestRun_CutSkillIsMarkedIncomplete(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\ndescription: d\n---\n" + numberedLines(20_000)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	reg.Register(tools.SkillTool{Set: skills.Scan(root, "", nil)})
	var a *Agent
	calls := 0
	client := &respondClient{respond: func(common.Request) []common.StreamEvent {
		calls++
		switch calls {
		case 3:
			setWindow(a, 128_000)
		case 4:
			return finalTurn("done")
		}
		return toolUseTurn(fmt.Sprintf("t%d", calls), "skill", `{"name":"x"}`)
	}}
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)
	setWindow(a, 12_000)
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		if got := toolResultText(sess.History, id); !strings.HasSuffix(got, "These instructions are incomplete. Read the rest of SKILL.md with the read tool before you follow them.]") {
			t.Errorf("%s: a cut skill does not say so: ...%q", id, got[max(0, len(got)-200):])
		}
	}
	if got := toolResultText(sess.History, "t3"); !strings.HasSuffix(got, "</skill>") {
		t.Errorf("the skill fits now, but was not loaded in full: %d bytes", len(got))
	}
}
