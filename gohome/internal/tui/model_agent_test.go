package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func TestAppendStreamTextLong(t *testing.T) {
	var e TimelineEntry
	for i := 0; i < 10000; i++ {
		appendStreamText(&e, "ab")
	}
	if e.Text != strings.Repeat("ab", 10000) {
		t.Errorf("text length %d, want 20000", len(e.Text))
	}
}

func TestAppendStreamTextAfterTextReplaced(t *testing.T) {
	var e TimelineEntry
	appendStreamText(&e, "a")
	e.Text = "z"
	appendStreamText(&e, "b")
	if e.Text != "zb" {
		t.Errorf("got %q, want zb", e.Text)
	}
}

func BenchmarkAppendStreamText(b *testing.B) {
	e := TimelineEntry{Text: strings.Repeat("x", 1<<20)}
	delta := strings.Repeat("y", 20)
	b.ReportAllocs()
	for b.Loop() {
		appendStreamText(&e, delta)
	}
}

func TestBackgroundDeltaKeepsLastFrame(t *testing.T) {
	m := spinnerFixture()
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSending}})
	addChild(m, "c1", "Review guard rules", true, "")
	before := m.View().Content

	m.Update(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"}})
	if !m.renderPending {
		t.Fatal("a background delta should keep the last frame")
	}
	tl := m.sessions["c1"].Timeline
	if len(tl) == 0 || tl[len(tl)-1].Text != "x" {
		t.Fatalf("child timeline missing the delta: %+v", tl)
	}
	if after := m.View().Content; after != before {
		t.Fatal("a background delta changed the frame")
	}
	m.Update(spinnerTickMsg{})
	if m.renderPending {
		t.Fatal("a spinner tick should clear renderPending")
	}
}

func TestFocusedDeltaStillRedraws(t *testing.T) {
	m := New(nil, "main")
	m.settings.RenderThrottleMs = 0
	m.winW, m.winH = 80, 24
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "hello there"}})
	if v := m.View().Content; !strings.Contains(v, "hello there") {
		t.Fatalf("focused delta not drawn:\n%s", v)
	}
	if m.renderPending {
		t.Fatal("focused delta without throttle must not set renderPending")
	}
}

func TestBackgroundDeltaKeepsFocusedThrottleTick(t *testing.T) {
	m := New(nil, "main")
	m.settings.RenderThrottleMs = 100
	m.winW, m.winH = 80, 24
	addChild(m, "c1", "task", true, "")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "first "}})
	m.View()

	m.Update(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"}})
	_, cmd := m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "second"}})
	if !m.throttleArmed || cmd == nil {
		t.Fatal("focused delta inside the window must arm a throttle tick")
	}
	m.Update(renderThrottleMsg{})
	if m.throttleArmed {
		t.Fatal("tick should disarm")
	}
	if v := m.View().Content; !strings.Contains(v, "first second") {
		t.Fatalf("focused text hidden after the tick:\n%s", v)
	}
}

func TestFocusedDeltaRedrawsAfterBackgroundDelta(t *testing.T) {
	m := New(nil, "main")
	m.settings.RenderThrottleMs = 0
	m.winW, m.winH = 80, 24
	addChild(m, "c1", "task", true, "")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "first "}})
	m.View()

	m.Update(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"}})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "second"}})

	if m.renderPending {
		t.Fatal("a focused delta that redraws must clear renderPending")
	}
	if v := m.View().Content; !strings.Contains(v, "first second") {
		t.Fatalf("focused text not drawn:\n%s", v)
	}
}
