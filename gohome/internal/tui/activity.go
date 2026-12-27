package tui

import (
	"cmp"
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

const toolArgWidth = 60

type step int

const (
	stepNone step = iota
	stepSending
	stepThinking
	stepGenerating
	stepRetrying
	stepCompacting
	stepNamed
)

var stepTexts = map[step]string{
	stepSending:    "Sending",
	stepThinking:   "Thinking",
	stepGenerating: "Generating",
	stepCompacting: "Compacting",
}

type activity struct {
	Step         step
	Name         string
	Since        time.Time
	SentAt       time.Time
	FirstToken   time.Duration
	RetryN       int
	RetryMax     int
	RetryAt      time.Time
	RetryErr     string
	RetryCompact bool
}

func (a *activity) start(s step, name string, now time.Time) {
	if a.Step != s || a.Name != name {
		a.Since = now
	}
	a.Step, a.Name = s, name
}

func (a *activity) restart(s step, name string, now time.Time) {
	a.Step, a.Name, a.Since = s, name, now
}

func (a *activity) apply(ev agent.Event, now time.Time) {
	switch ev.Kind {
	case agent.EventSending:
		a.restart(stepSending, "", now)
		a.SentAt = now
		a.FirstToken = 0
	case agent.EventThinkingDelta, agent.EventTokenDelta:
		if a.FirstToken == 0 && !a.SentAt.IsZero() && now.After(a.SentAt) {
			a.FirstToken = now.Sub(a.SentAt)
		}
		if ev.Kind == agent.EventThinkingDelta {
			a.start(stepThinking, "", now)
		} else {
			a.start(stepGenerating, "", now)
		}
	case agent.EventToolStarted:
		name := "Running " + cutLabel(ev.ToolName, chipLabelWidth)
		if arg := cutLabel(extractToolArg(ev.ToolName, ev.InputJSON), toolArgWidth); arg != "" {
			name += ": " + arg
		}
		a.restart(stepNamed, name, now)
	case agent.EventRetrying:
		a.restart(stepRetrying, "", now)
		a.RetryCompact = ev.RetryCompact
		a.RetryN = ev.RetryAttempt
		a.RetryMax = ev.RetryMax
		a.RetryAt = now.Add(ev.RetryDelay)
		a.RetryErr = ev.ErrMessage
		a.SentAt = a.RetryAt
		a.FirstToken = 0
	case agent.EventCompacting:
		a.restart(stepCompacting, "", now)
	}
}

func formatActivity(a activity, now time.Time) string {
	switch a.Step {
	case stepNone:
		return ""
	case stepRetrying:
		n := fmt.Sprint(a.RetryN)
		if a.RetryMax >= 0 {
			n = fmt.Sprintf("%d/%d", a.RetryN, a.RetryMax)
		}
		sending, retrying := stepTexts[stepSending], "Retrying"
		if a.RetryCompact {
			sending, retrying = stepTexts[stepCompacting], "Retrying compaction"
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
	s := cmp.Or(a.Name, stepTexts[a.Step]) + " · " + formatElapsed(max(now.Sub(a.Since), 0))
	if (a.Step == stepGenerating || a.Step == stepThinking) && a.FirstToken > 0 {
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

func (m *Model) setActivity(id, name string) {
	if sv := m.sessions[id]; sv != nil {
		sv.activity.start(stepNamed, name, m.now())
	}
}
