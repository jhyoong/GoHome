package tui

import (
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

const toolArgWidth = 60

type activity struct {
	Label        string
	Since        time.Time
	SentAt       time.Time
	FirstToken   time.Duration
	RetryN       int
	RetryMax     int
	RetryAt      time.Time
	RetryErr     string
	RetryCompact bool
}

func (a *activity) start(label string, now time.Time) {
	if a.Label != label {
		a.Since = now
	}
	a.Label = label
}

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
		a.RetryCompact = a.Label == "Compacting" || (a.Label == "Retrying" && a.RetryCompact)
		a.Label = "Retrying"
		a.Since = now
		a.RetryN = ev.RetryAttempt
		a.RetryMax = ev.RetryMax
		a.RetryAt = now.Add(ev.RetryDelay)
		a.RetryErr = ev.ErrMessage
		a.SentAt = a.RetryAt
		a.FirstToken = 0
	case agent.EventCompacting:
		a.Label = "Compacting"
		a.Since = now
	}
}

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

func (m *Model) spinnerText(now time.Time) string {
	if sv := m.sessions[m.focused]; sv != nil && m.focused != m.mainID && sv.ChildRunning {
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

func (m *Model) setActivity(id, label string) {
	if sv := m.sessions[id]; sv != nil {
		sv.activity.start(label, m.now())
	}
}
