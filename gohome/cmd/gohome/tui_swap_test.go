package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestTUISwap_RacesWithTheEndOfARun(t *testing.T) {
	t.Parallel()
	client := &llmtest.Client{Events: []common.StreamEvent{{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn")}}
	l := startTUILoop(t, client)
	home, cwd := t.TempDir(), t.TempDir()
	created := &createdFiles{}
	t.Cleanup(func() {
		_ = l.state.Writer().Close()
		_ = l.state.SessionLock().Release()
	})
	var swaps atomic.Int32
	applied := func(id string, err error) {
		swaps.Add(1)
		if active := l.state.Session().ID; err != nil || active != id {
			t.Errorf("swap to %q: active session %q, err %v; want it applied at once", id, active, err)
		}
	}
	l.model.SetSlashCallbacks(tui.SlashCallbacks{
		CancelSession: l.loop.cancelRun,
		ListSessions:  func() ([]session.Listing, error) { return session.List(home, cwd) },
		NewSession: func() (string, error) {
			id, err := newSession(l.state, home, cwd, created)
			applied(id, err)
			return id, err
		},
		ResumeSession: func(li session.Listing) (*session.Session, []*session.Session, error) {
			s, children, err := resumeSession(l.state, home, cwd, li)
			if err == nil || !strings.Contains(err.Error(), "already open here") {
				applied(li.ID, err)
			}
			return s, children, err
		},
	})

	const n = 60
	for i := range n {
		l.submit(fmt.Sprintf("message %d", i))
		time.Sleep(time.Duration((i%12)*(i%12)) * 50 * time.Microsecond)
		l.submit("/new")
		l.waitRuns(t, i+1)
		before := swaps.Load()
		l.submit("/new")
		waitFor(t, "a swap after the run", func() bool { return swaps.Load() > before })
		if i%2 == 1 {
			l.submit("/resume")
			waitFor(t, "the session browser", func() bool { return l.model.shows("message ") })
			before = swaps.Load()
			l.prog.Send(tea.KeyPressMsg{Code: tea.KeyDown})
			l.submit("")
			waitFor(t, "the resume", func() bool { return swaps.Load() > before })
		}
	}
	t.Logf("%d of %d early /new calls came after the run", int(swaps.Load())-n-n/2, n)
	if n := l.model.count(agent.EventRunDone); n == 0 {
		t.Error("no run ended")
	}
	l.stop(t)
}
