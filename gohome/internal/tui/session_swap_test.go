package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func parkedSession() *session.Session {
	s := session.NewSession("p1", "", "", "")
	s.History = parkedHist()
	s.Parked = &session.Parked{ToolUseID: "t1"}
	return s
}

func TestSessionCommandsRefusedInEveryBusyState(t *testing.T) {
	states := map[string]func(*testing.T) *Model{
		"sent, not taken by the loop": func(*testing.T) *Model {
			m := sizedModel(80, 24)
			submit(m, "work")
			return m
		},
		"running":  sentRun,
		"stopping": stoppingRun,
		"stopping with a waiting message": func(t *testing.T) *Model {
			m := stoppingRun(t)
			submit(m, "next")
			return m
		},
		"queued message sent at RunDone": func(t *testing.T) *Model {
			m := stoppingRun(t)
			submit(m, "next")
			runDone(m)
			return m
		},
		"compact": func(*testing.T) *Model {
			m := sizedModel(80, 24)
			submit(m, "/compact")
			return m
		},
		"parked call at startup": func(t *testing.T) *Model {
			m := parkedModel(t)
			m.Init()
			return m
		},
		"parked call after /resume": func(*testing.T) *Model {
			m := sizedModel(80, 24)
			m.SetSlashCallbacks(SlashCallbacks{
				ListSessions: func() ([]session.Listing, error) { return []session.Listing{{ID: "p1"}}, nil },
				ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
					return parkedSession(), nil, nil
				},
			})
			submit(m, "/resume")
			pressKey(m, enterKey)
			return m
		},
		"subagent view": func(t *testing.T) *Model {
			m, childID := startRunWithChild(t)
			focusSession(t, m, childID)
			return m
		},
		"subagent run done": func(t *testing.T) *Model {
			m, childID := startRunWithChild(t)
			sendEvent(m, childID, agent.EventRunDone)
			sendEvent(m, childID, agent.EventSessionEnded)
			return m
		},
		"approval prompt": func(t *testing.T) *Model {
			m := sentRun(t)
			sendReq(m, bgShellReq)
			return m
		},
		"background menu": func(t *testing.T) *Model {
			m, _ := menuModel(t, nil)
			m.Update(ctrlZ)
			return m
		},
		"in the background": func(t *testing.T) *Model {
			m, _ := menuModel(t, nil)
			m.Update(ctrlZ)
			pressKey(m, enterKey)
			runDone(m)
			if !m.detached {
				t.Fatal("setup: not detached")
			}
			return m
		},
	}
	for name, build := range states {
		t.Run(name, func(t *testing.T) {
			m := build(t)
			calls := 0
			m.slashCB.NewSession = func() (string, error) { calls++; return "other", nil }
			m.slashCB.ListSessions = func() ([]session.Listing, error) { calls++; return []session.Listing{{ID: "old"}}, nil }
			for _, cmd := range []string{"/new", "/resume"} {
				m.handleSlashCommand(cmd)
			}
			if calls != 0 || !m.runActive() {
				t.Errorf("%d session callbacks, run active %v; want 0 in a busy state", calls, m.runActive())
			}
		})
	}
}

func TestNoRunStartsUnderTheSessionBrowser(t *testing.T) {
	m := parkedModel(t)
	m.modelMissing = true
	m.Init()
	var activeAtSwap []bool
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) { return []session.Listing{{ID: "p2"}}, nil },
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			activeAtSwap = append(activeAtSwap, m.runActive())
			return parkedSession(), nil, nil
		},
	})
	submit(m, "/resume")
	m.modelMissing = false

	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyDown},
		tea.PasteMsg{Content: "p"},
		ExternalEditorMsg{Content: "text"},
		AgentEventMsg{SessionID: "p1", Ev: agent.Event{Kind: agent.EventRunDone}},
		AgentEventMsg{SessionID: "p1-sub-1", Ev: agent.Event{Kind: agent.EventRunDone}},
	} {
		m.Update(msg)
		if m.runActive() || m.activeModal == nil {
			t.Fatalf("%T: run active %v, browser open %v; want idle and open", msg, m.runActive(), m.activeModal != nil)
		}
	}

	pressKey(m, enterKey)
	if len(activeAtSwap) != 1 || activeAtSwap[0] {
		t.Errorf("run active at the swap = %v, want one swap while idle", activeAtSwap)
	}
	if !m.runActive() {
		t.Error("the parked call of the resumed session did not start")
	}
}
