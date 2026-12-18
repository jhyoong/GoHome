package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

var activityNow = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// TestFormatActivity checks one line per state. Times use formatElapsed, so
// whole seconds read "22.0s" and "4.0s".
func TestFormatActivity(t *testing.T) {
	now := activityNow
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	tests := []struct {
		name string
		a    activity
		want string
	}{
		{"sending", activity{Label: "Sending", Since: ago(3200 * time.Millisecond)}, "Sending · 3.2s"},
		{"thinking", activity{Label: "Thinking", Since: ago(14 * time.Second)}, "Thinking · 14.0s"},
		{"generating", activity{Label: "Generating", Since: ago(22 * time.Second), FirstToken: 1100 * time.Millisecond},
			"Generating · 22.0s · first token 1.1s"},
		{"running", activity{Label: "Running shell: go test ./...", Since: ago(64 * time.Second)},
			"Running shell: go test ./... · 1m04s"},
		{"retrying", activity{Label: "Retrying", Since: ago(time.Second), RetryN: 2, RetryMax: 5,
			RetryAt: now.Add(4 * time.Second), RetryErr: "503 Service Unavailable"},
			"Retrying (2/5) in 4.0s · 503 Service Unavailable"},
		{"retrying no limit", activity{Label: "Retrying", RetryN: 7, RetryMax: -1,
			RetryAt: now.Add(1500 * time.Millisecond), RetryErr: "http 503\nbody"},
			"Retrying (7) in 1.5s · http 503"},
		{"retrying countdown", activity{Label: "Retrying", RetryN: 2, RetryMax: 5,
			RetryAt: now.Add(300 * time.Millisecond), RetryErr: "refused"},
			"Retrying (2/5) in 0.3s · refused"},
		{"resend at RetryAt", activity{Label: "Retrying", RetryN: 2, RetryMax: 5,
			RetryAt: now, RetryErr: "refused"},
			"Sending (retry 2/5) · 0.0s"},
		{"resend after RetryAt", activity{Label: "Retrying", RetryN: 2, RetryMax: 5,
			RetryAt: now.Add(-3100 * time.Millisecond), RetryErr: "refused"},
			"Sending (retry 2/5) · 3.1s"},
		{"resend no limit", activity{Label: "Retrying", RetryN: 7, RetryMax: -1,
			RetryAt: now.Add(-time.Second), RetryErr: "refused"},
			"Sending (retry 7) · 1.0s"},
		{"compacting", activity{Label: "Compacting", Since: ago(8 * time.Second)}, "Compacting · 8.0s"},
		{"empty", activity{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatActivity(tt.a, now); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestActivityFirstTokenMeasuredFromSending(t *testing.T) {
	t0 := activityNow
	var a activity
	a.apply(agent.Event{Kind: agent.EventSending}, t0)
	if a.Label != "Sending" || !a.Since.Equal(t0) || !a.SentAt.Equal(t0) {
		t.Fatalf("after sending: %+v", a)
	}
	a.apply(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "a"}, t0.Add(1100*time.Millisecond))
	if a.FirstToken != 1100*time.Millisecond {
		t.Errorf("FirstToken = %v, want 1.1s", a.FirstToken)
	}
	if a.Label != "Generating" || !a.Since.Equal(t0.Add(1100*time.Millisecond)) {
		t.Errorf("after first delta: %+v", a)
	}
	a.apply(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "b"}, t0.Add(5*time.Second))
	if a.FirstToken != 1100*time.Millisecond {
		t.Errorf("second delta changed FirstToken to %v", a.FirstToken)
	}
	if !a.Since.Equal(t0.Add(1100 * time.Millisecond)) {
		t.Errorf("Since moved on a delta with the same label: %v", a.Since)
	}
	// A new request clears FirstToken.
	a.apply(agent.Event{Kind: agent.EventSending}, t0.Add(10*time.Second))
	if a.FirstToken != 0 {
		t.Errorf("FirstToken after sending = %v, want 0", a.FirstToken)
	}
}

func TestActivityApplyToolStartedAndRetry(t *testing.T) {
	now := activityNow
	var a activity
	a.apply(agent.Event{Kind: agent.EventToolStarted, ToolName: "shell", InputJSON: `{"command":"go test ./..."}`}, now)
	if a.Label != "Running shell: go test ./..." {
		t.Errorf("label = %q", a.Label)
	}
	a.apply(agent.Event{Kind: agent.EventToolStarted, ToolName: "todo"}, now)
	if a.Label != "Running todo" {
		t.Errorf("label = %q", a.Label)
	}
	a.apply(agent.Event{Kind: agent.EventRetrying, RetryAttempt: 2, RetryMax: 5, RetryDelay: 4 * time.Second, ErrMessage: "503 Service Unavailable"}, now)
	if got := formatActivity(a, now); got != "Retrying (2/5) in 4.0s · 503 Service Unavailable" {
		t.Errorf("retry line = %q", got)
	}
	a.apply(agent.Event{Kind: agent.EventCompacting}, now)
	if a.Label != "Compacting" {
		t.Errorf("label = %q", a.Label)
	}
}

// TestActivityCompactionRetry checks that a retry of the compaction request
// says so, while it waits and after the resend, and that a later retry of a
// normal request does not.
func TestActivityCompactionRetry(t *testing.T) {
	now := activityNow
	var a activity
	a.apply(agent.Event{Kind: agent.EventCompacting}, now)
	retry := agent.Event{Kind: agent.EventRetrying, RetryAttempt: 1, RetryMax: 3, RetryDelay: 2 * time.Second, ErrMessage: "503 Service Unavailable"}
	a.apply(retry, now)
	if got := formatActivity(a, now); got != "Retrying compaction (1/3) in 2.0s · 503 Service Unavailable" {
		t.Errorf("waiting: %q", got)
	}
	if got := formatActivity(a, now.Add(3*time.Second)); got != "Compacting (retry 1/3) · 1.0s" {
		t.Errorf("after the wait: %q", got)
	}
	retry.RetryAttempt = 2
	a.apply(retry, now.Add(3*time.Second))
	if got := formatActivity(a, now.Add(3*time.Second)); got != "Retrying compaction (2/3) in 2.0s · 503 Service Unavailable" {
		t.Errorf("second retry: %q", got)
	}

	a.apply(agent.Event{Kind: agent.EventSending}, now.Add(10*time.Second))
	a.apply(retry, now.Add(10*time.Second))
	if got := formatActivity(a, now.Add(10*time.Second)); got != "Retrying (2/3) in 2.0s · 503 Service Unavailable" {
		t.Errorf("request retry after compaction: %q", got)
	}
}

// spinnerFixture returns a model with a fixed clock and an active spinner.
func spinnerFixture() *Model {
	m := New(nil, "main")
	m.winW, m.winH = 120, 30
	m.now = func() time.Time { return activityNow }
	return m
}

func TestChildEventsDoNotChangeMainSpinner(t *testing.T) {
	m := spinnerFixture()
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSending}})
	addChild(m, "c1", "Review guard rules", true, "")
	m.sessions["c1"].StartedAt = activityNow.Add(-38 * time.Second)
	m.sessions["main"].Timeline[len(m.sessions["main"].Timeline)-1].Status = "pending"
	m.Update(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventToolStarted,
		ToolName: "shell", InputJSON: `{"command":"go vet ./..."}`}})

	got := m.spinnerText(activityNow)
	if got != "Subagent 1/1: Review guard rules · 38.0s" {
		t.Errorf("main spinner = %q", got)
	}
	if strings.Contains(got, "go vet") {
		t.Errorf("main spinner shows the child's tool: %q", got)
	}
	if v := m.View().Content; !strings.Contains(v, "Subagent 1/1: Review guard rules · 38.0s") {
		t.Errorf("view does not show the main spinner text:\n%s", v)
	}

	// The child's own view shows its activity.
	m.setFocus("c1")
	if got := m.spinnerText(activityNow); got != "Running shell: go vet ./... · 0.0s" {
		t.Errorf("child spinner = %q", got)
	}
}

func TestSpinnerShowsSubagentIndex(t *testing.T) {
	m := spinnerFixture()
	main := m.sessions["main"]
	main.Timeline = append(main.Timeline,
		TimelineEntry{Kind: KindTool, ToolName: "subagent", Status: "success"},
		TimelineEntry{Kind: KindAssistant, Text: "Starting three"})
	addChild(m, "c1", "Read the docs", false, "done")
	addChild(m, "c2", "Review guard rules", true, "")
	main.Timeline[len(main.Timeline)-1].Status = "pending"
	addWaiting(m, "Write tests")
	m.sessions["c2"].StartedAt = activityNow.Add(-5 * time.Second)

	got := m.spinnerText(activityNow)
	if got != "Subagent 2/3: Review guard rules · 5.0s" {
		t.Errorf("got %q", got)
	}
}

func TestSpinnerTextMainActivity(t *testing.T) {
	m := spinnerFixture()
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSending}})
	if got := m.spinnerText(activityNow.Add(3200 * time.Millisecond)); got != "Sending · 3.2s" {
		t.Errorf("got %q", got)
	}
	if v := m.View().Content; !strings.Contains(v, "Sending · 0.0s") || !strings.Contains(v, "(Esc Esc to cancel)") {
		t.Errorf("view:\n%s", v)
	}
}
