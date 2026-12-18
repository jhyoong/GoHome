package tui

import (
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// toolArgWidth caps the tool argument shown in the spinner.
const toolArgWidth = 60

// activity is what one session is doing now, for the spinner line.
type activity struct {
	Label      string        // "Sending" | "Thinking" | "Generating" | "Running <tool>: <arg>" | "Retrying" | "Compacting"
	Since      time.Time     // start of the current step
	SentAt     time.Time     // last EventSending
	FirstToken time.Duration // time to first token of the current reply; 0 until known
	RetryN     int
	RetryMax   int
	RetryAt    time.Time
	RetryErr   string
	// RetryCompact is true while the retried request is the compaction
	// request.
	RetryCompact bool
}

// start begins a new step. Since moves only when the label changes.
func (a *activity) start(label string, now time.Time) {
	if a.Label != label {
		a.Since = now
	}
	a.Label = label
}

// apply updates a from one event of its session.
func (a *activity) apply(ev agent.Event, now time.Time) {
	switch ev.Kind {
	case agent.EventSending:
		a.Label = "Sending"
		a.Since = now
		a.SentAt = now
		a.FirstToken = 0
	case agent.EventThinkingDelta, agent.EventTokenDelta:
		if a.FirstToken == 0 && !a.SentAt.IsZero() && now.After(a.SentAt) {
			a.FirstToken = now.Sub(a.SentAt)
		}
		if ev.Kind == agent.EventThinkingDelta {
			a.start("Thinking", now)
		} else {
			a.start("Generating", now)
		}
	case agent.EventToolStarted:
		label := "Running " + cutLabel(ev.ToolName, chipLabelWidth)
		if arg := cutLabel(extractToolArg(ev.ToolName, ev.InputJSON), toolArgWidth); arg != "" {
			label += ": " + arg
		}
		a.Label = label
		a.Since = now
	case agent.EventRetrying:
		// Compaction sends no events of its own between Compacting and its
		// retries, so a retry right after Compacting, or after a compaction
		// retry, is a compaction retry.
		a.RetryCompact = a.Label == "Compacting" || (a.Label == "Retrying" && a.RetryCompact)
		a.Label = "Retrying"
		a.Since = now
		a.RetryN = ev.RetryAttempt
		a.RetryMax = ev.RetryMax
		a.RetryAt = now.Add(ev.RetryDelay)
		a.RetryErr = ev.ErrMessage
		// The request is sent again when the wait ends, so the first token
		// is measured from then.
		a.SentAt = a.RetryAt
		a.FirstToken = 0
	case agent.EventCompacting:
		a.Label = "Compacting"
		a.Since = now
	}
}

// formatActivity returns the spinner text for a, or "" when a has no step.
func formatActivity(a activity, now time.Time) string {
	switch a.Label {
	case "":
		return ""
	case "Retrying":
		n := fmt.Sprint(a.RetryN)
		if a.RetryMax >= 0 {
			n = fmt.Sprintf("%d/%d", a.RetryN, a.RetryMax)
		}
		sending, retrying := "Sending", "Retrying"
		if a.RetryCompact {
			sending, retrying = "Compacting", "Retrying compaction"
		}
		// The wait is over and the request was sent again; no Sending
		// event follows a retry, so the resend is shown from here.
		if !now.Before(a.RetryAt) {
			return fmt.Sprintf("%s (retry %s) · %s", sending, n, formatElapsed(now.Sub(a.RetryAt)))
		}
		s := fmt.Sprintf("%s (%s) in %s", retrying, n, formatElapsed(a.RetryAt.Sub(now)))
		if e := firstLineReason(a.RetryErr); e != "" {
			s += " · " + e
		}
		return s
	}
	s := a.Label + " · " + formatElapsed(max(now.Sub(a.Since), 0))
	if (a.Label == "Generating" || a.Label == "Thinking") && a.FirstToken > 0 {
		s += " · first token " + formatElapsed(a.FirstToken)
	}
	return s
}

// spinnerText returns the spinner text for the focused view: a running
// child's own activity, the running subagent of main, or main's activity.
func (m *Model) spinnerText(now time.Time) string {
	if sv := m.sessions[m.focused]; sv != nil && m.focused != m.mainID && sv.InFlight {
		return formatActivity(sv.activity, now)
	}
	if s := m.runningSubagentText(now); s != "" {
		return s
	}
	if sv := m.sessions[m.mainID]; sv != nil {
		return formatActivity(sv.activity, now)
	}
	return ""
}

// runningSubagentText returns "Subagent <i>/<n>: <task> · <elapsed>" for a
// running subagent call of main, or "". n counts the subagent calls in the
// block of tool entries that holds it; i is its place in that block.
func (m *Model) runningSubagentText(now time.Time) string {
	main := m.sessions[m.mainID]
	if main == nil {
		return ""
	}
	tl := main.Timeline
	for k := len(tl) - 1; k >= 0; k-- {
		e := &tl[k]
		if e.Kind != KindTool || e.ToolName != "subagent" {
			continue
		}
		if st, _ := m.subagentStateOf(m.mainID, e); st != stateRunning {
			continue
		}
		lo, hi := k, k
		for lo > 0 && tl[lo-1].Kind == KindTool {
			lo--
		}
		for hi < len(tl)-1 && tl[hi+1].Kind == KindTool {
			hi++
		}
		i, n := 0, 0
		for j := lo; j <= hi; j++ {
			if tl[j].ToolName != "subagent" {
				continue
			}
			n++
			if j == k {
				i = n
			}
		}
		child := m.sessions[e.ChildSessionID]
		task := child.Task
		if task == "" {
			task = subagentCallTask(e)
		}
		s := fmt.Sprintf("Subagent %d/%d: %s", i, n, chipLabel(task))
		if !child.StartedAt.IsZero() {
			s += " · " + formatElapsed(max(now.Sub(child.StartedAt), 0))
		}
		return s
	}
	return ""
}

// setActivity starts step label in session id's activity, if the session
// has a view.
func (m *Model) setActivity(id, label string) {
	if sv := m.sessions[id]; sv != nil {
		sv.activity.start(label, m.now())
	}
}
