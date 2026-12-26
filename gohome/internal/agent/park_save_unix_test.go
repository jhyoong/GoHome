//go:build darwin || linux

package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func limitFileSize(t *testing.T, n uint64) (restore func()) {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: old.Max}); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResumeParked_UnsavedApprovalInSubagentKeepsBothParked(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))
	st, err := os.Stat(r.childPath())
	if err != nil {
		t.Fatal(err)
	}
	parentLines := r.lines(r.path)

	p := r.start(&approver{})
	p.onRun(func() { t.Error("the tool ran") })
	restore := func() {}
	p.fe.approvalFunc = func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		restore = limitFileSize(t, 0)
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}
	err = p.a.ResumeParked(context.Background(), p.sess)
	restore()
	r.stop(p)

	requireStillWaits(t, r, p, err, "s1")
	if !errors.Is(err, syscall.EFBIG) {
		t.Errorf("err = %v, want the cause in it", err)
	}
	if n := p.fe.count(EventError); n != 2 {
		t.Errorf("%d error events, want one for each session", n)
	}
	if ev, ok := p.fe.first(EventSessionEnded); !ok || ev.EndReason != "parked" {
		t.Errorf("session_ended = %+v, want reason parked", ev)
	}
	if got := r.lines(r.path); len(got) != len(parentLines) {
		t.Errorf("parent file = %q, want %q", got, parentLines)
	}
	after, err := os.Stat(r.childPath())
	if err != nil || after.Size() != st.Size() {
		t.Errorf("child file has %d bytes (err %v), want %d", after.Size(), err, st.Size())
	}
	if child := r.load(r.childPath()); child.Parked == nil || child.Parked.ToolUseID != "c1" {
		t.Errorf("child Parked = %+v, want c1", child.Parked)
	}

	ap := &approver{}
	p = r.start(ap, textTurns("child answer", "parent answer")...)
	p.resume(t)
	if len(ap.asked) != 1 || lastTextIn(p.sess.History) != "parent answer" {
		t.Errorf("asked for %v, last reply %q", ap.asked, lastTextIn(p.sess.History))
	}
}

func TestRun_OrdinaryCallDoesNotWaitForTheFile(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "s.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	file, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	r := newParkRig(t)
	p := r.start(&approver{}, toolTurn("", "fake:t1"), textTurns("done")[0])
	w := sessiontest.OpenWriter(t, fifo)
	p.a.State = NewSessionState(p.sess, w, p.client)
	w.Emit(session.Warning{Message: string(make([]byte, 1<<20))})

	ran := make(chan struct{})
	p.onRun(func() { close(ran) })
	done := make(chan error, 1)
	go func() { done <- p.a.Run(context.Background(), p.sess) }()
	select {
	case <-ran:
	case <-time.After(20 * time.Second):
		t.Error("the tool waited for the session file")
	}
	go func() { _, _ = io.Copy(io.Discard, file) }()
	if err := <-done; err != nil || errors.Is(err, tools.ErrParked) {
		t.Errorf("Run = %v", err)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}
