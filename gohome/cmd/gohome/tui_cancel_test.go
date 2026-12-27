package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

type watchedModel struct {
	*tui.Model
	mu     sync.Mutex
	counts map[agent.EventKind]int
	view   string
}

func (w *watchedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := w.Model.Update(msg)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.view = tui.StripAnsi(w.Model.View().Content)
	if ev, ok := msg.(tui.AgentEventMsg); ok {
		w.counts[ev.Ev.Kind]++
	}
	return w, cmd
}

func (w *watchedModel) count(kind agent.EventKind) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.counts[kind]
}

func (w *watchedModel) shows(text string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Contains(w.view, text)
}

type stubbornTool struct{ started, release chan struct{} }

func (stubbornTool) Name() string                 { return "stubborn" }
func (stubbornTool) Description() string          { return "ignores a cancel" }
func (stubbornTool) InputSchema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (s stubbornTool) Execute(context.Context, json.RawMessage) (tools.Result, error) {
	close(s.started)
	<-s.release
	return tools.Result{Content: "stopped at last"}, nil
}

func stubbornClient() *llmtest.Client {
	return &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventToolCallDone, ToolCallID: "t1", ToolName: "stubborn", InputJSON: `{}`}, turnEnd("tool_use")},
	}, Events: []common.StreamEvent{{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn")}}
}

type tuiLoop struct {
	*testLoop
	model *watchedModel
	prog  *tea.Program
}

func startTUILoop(t *testing.T, client common.Client, extra ...tools.Tool) *tuiLoop {
	t.Helper()
	fe := tui.NewFrontend()
	l := startLoop(t, fe, client)
	for _, tool := range extra {
		l.loop.a.Tools.Register(tool)
	}
	l.loop.a.Guard.SetYolo(true)
	m := tui.New(fe, l.sess.ID)
	m.SetSlashCallbacks(tui.SlashCallbacks{CancelSession: l.loop.cancelRun})
	w := &watchedModel{Model: m, counts: map[agent.EventKind]int{}}
	p := tea.NewProgram(w, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignals(), tea.WithWindowSize(80, 24))
	fe.SetProgram(p)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = p.Run()
	}()
	t.Cleanup(func() {
		p.Kill()
		<-ended
	})
	return &tuiLoop{testLoop: l, model: w, prog: p}
}

func (l *tuiLoop) submit(text string) {
	if text != "" {
		l.prog.Send(tea.PasteMsg{Content: text})
	}
	l.prog.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func (l *tuiLoop) waitRuns(t *testing.T, n int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("run %d to end", n), func() bool { return l.model.count(agent.EventRunDone) == n })
}

func userTexts(history []common.Message) []string {
	var out []string
	for _, m := range history {
		if m.Role == common.RoleUser {
			out = append(out, m.Content[0].Text)
		}
	}
	return out
}

func TestTUICancel_MessageWaitingForAStoppingRun(t *testing.T) {
	tool := stubbornTool{started: make(chan struct{}), release: make(chan struct{})}
	client := stubbornClient()
	l := startTUILoop(t, client, tool)
	release := sync.OnceFunc(func() { close(tool.release) })
	t.Cleanup(release)

	l.submit("one")
	<-tool.started
	l.submit("/cancel")
	l.submit("two")
	waitFor(t, "the message to wait", func() bool { return l.model.shows("[1] two") })
	l.submit("/cancel")
	waitFor(t, "the message to be back", func() bool { return l.model.shows("Unsent messages are back in the editor") })
	release()
	l.waitRuns(t, 1)
	if n := len(client.Requests()); n != 1 {
		t.Errorf("%d model requests, want 1", n)
	}

	l.submit("")
	l.waitRuns(t, 2)
	l.stop(t)
	if got := userTexts(l.sess.History); len(got) != 2 || got[1] != "two" {
		t.Errorf("user messages = %q, want one and two", got)
	}
}

func TestTUICancel_BetweenTwoRuns(t *testing.T) {
	tool := stubbornTool{started: make(chan struct{}), release: make(chan struct{})}
	client := stubbornClient()
	l := startTUILoop(t, client, tool)
	next := make(chan struct{})
	l.loop.onRunEnd = func(_, _ string) { <-next }
	releaseTool := sync.OnceFunc(func() { close(tool.release) })
	releaseLoop := sync.OnceFunc(func() { close(next) })
	t.Cleanup(func() { releaseTool(); releaseLoop() })

	l.submit("one")
	<-tool.started
	l.submit("/cancel")
	l.submit("two")
	releaseTool()
	l.waitRuns(t, 1)
	waitFor(t, "the message to be sent", func() bool { return l.model.shows("> two") })
	l.submit("/cancel")
	waitFor(t, "the cancel", func() bool { return !l.model.shows("Esc Esc to cancel") })
	releaseLoop()
	l.waitRuns(t, 2)
	if n := len(client.Requests()); n != 1 || l.model.count(agent.EventRewound) != 1 {
		t.Errorf("%d model requests, %d rewound; want 1 and 1", n, l.model.count(agent.EventRewound))
	}

	l.submit("")
	l.waitRuns(t, 3)
	l.stop(t)
	if got := userTexts(l.sess.History); len(got) != 2 || got[1] != "two" {
		t.Errorf("user messages = %q, want one and two", got)
	}
}

func TestTUICancel_RacesWithTheEndOfARun(t *testing.T) {
	t.Parallel()
	client := &llmtest.Client{Events: []common.StreamEvent{{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn")}}
	l := startTUILoop(t, client)

	const n = 150
	runs, rewound := 0, 0
	for i := range n {
		l.submit(fmt.Sprintf("message %d", i))
		time.Sleep(time.Duration((i%12)*(i%12)) * 50 * time.Microsecond)
		l.submit("/cancel")
		runs++
		l.waitRuns(t, runs)
		if l.model.count(agent.EventRewound) > rewound {
			rewound++
			l.submit("")
			runs++
			l.waitRuns(t, runs)
		}
	}
	t.Logf("%d of %d messages were cancelled in time", rewound, n)
	l.stop(t)

	got := userTexts(l.sess.History)
	if len(got) != n || len(l.sess.History) != 2*n {
		t.Fatalf("%d user messages in %d entries, want %d and %d", len(got), len(l.sess.History), n, 2*n)
	}
	for i, text := range got {
		if text != fmt.Sprintf("message %d", i) {
			t.Fatalf("message %d = %q", i, text)
		}
	}
}
