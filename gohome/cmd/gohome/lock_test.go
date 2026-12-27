package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
)

func savedSession(t *testing.T, home, cwd string) string {
	t.Helper()
	start := session.SessionStart{ID: "old1", CWD: cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	writeSession(t, home, cwd, start, "first")
	return session.SessionPath(home, cwd, start.ID, start.StartedAt)
}

func holdLock(t *testing.T, path string, mode session.LockMode) {
	t.Helper()
	sessiontest.HoldLock(t, path, session.LockInfo{PID: 4321, Mode: mode})
}

func addUnloadableLine(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(readText(t, path)+`{"type":"session_start","id":"old1"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOpenSession_LocksSessionFile(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	a := &app{home: home, cwd: cwd, needsWizard: true, created: &createdFiles{}}
	if err := a.open(openOptions{}, io.Discard); err != nil {
		t.Fatalf("open: %v", err)
	}
	path := a.created.paths[0]
	info, live, err := session.ReadLock(path)
	if err != nil || !live || info.Mode != session.LockForeground || info.PID != os.Getpid() {
		t.Errorf("lock = %+v, live %v, err %v; want a live foreground lock of this process", info, live, err)
	}
	a.finish("exit", io.Discard)
	sessiontest.CheckLive(t, path, false)
	for _, p := range []string{path, session.LockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind (err %v)", filepath.Base(p), err)
		}
	}
}

func TestOpenSession_BackgroundLockedSetsViewer(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	holdLock(t, path, session.LockBackground)

	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	if err := a.openSession(openOptions{resume: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	if a.viewerPath != path {
		t.Errorf("viewerPath = %q, want %q", a.viewerPath, path)
	}
	if a.writer != nil || a.sess != nil || a.lock != nil {
		t.Errorf("writer %v, sess %v, lock %v; want none", a.writer, a.sess, a.lock)
	}
}

const testSettings = `{"defaultModel": "main", "modelConfig": {
  "main": {"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "m", "contextWindow": 1000}}}`

func activeState(t *testing.T, cwd string) (*agent.SessionState, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "2026-12-23-cur.jsonl")
	lock, err := lockSession(path)
	if err != nil {
		t.Fatalf("lockSession: %v", err)
	}
	sess := session.NewSession("cur", cwd, "m", "m")
	w := sessiontest.OpenWriter(t, path)
	w.Emit(sess.StartEvent())
	state := agent.NewSessionState(sess, w, nil)
	state.SetSessionLock(lock)
	t.Cleanup(func() {
		_ = state.Writer().Close()
		_ = state.SessionLock().Release()
	})
	return state, path
}

func TestInUseError(t *testing.T) {
	for _, c := range []struct {
		info session.LockInfo
		want string
	}{
		{session.LockInfo{PID: 7, Mode: session.LockBackground}, "session old1 is open in another gohome process (pid 7, running in the background); watch it with: gohome --session old1"},
		{session.LockInfo{PID: 7, Mode: session.LockForeground}, "session old1 is open in another gohome process (pid 7)"},
		{session.LockInfo{}, "session old1 is open in another gohome process"},
	} {
		err := inUseError("/x/2026-12-23-old1.jsonl", c.info)
		if err.Error() != c.want || !errors.Is(err, errSessionInUse) {
			t.Errorf("%+v: err = %q, want %q", c.info, err, c.want)
		}
	}
}

func TestResumeSession_RefusesLockedTarget(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	holdLock(t, path, session.LockForeground)
	state, curPath := activeState(t, cwd)
	writer := state.Writer()

	_, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path})
	if !errors.Is(err, errSessionInUse) {
		t.Errorf("err = %v, want errSessionInUse", err)
	}
	if state.Session().ID != "cur" || state.Writer() != writer {
		t.Errorf("active session = %q, want cur with its writer", state.Session().ID)
	}
	sessiontest.CheckLive(t, curPath, true)
}

func TestReportUnsaved(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	state, _ := activeState(t, cwd)
	var notices []string
	swap := func(want error) {
		t.Helper()
		defer reportUnsaved(state, func(text string) { notices = append(notices, text) })()
		if _, err := newSession(state, home, cwd, &createdFiles{}); !errors.Is(err, want) {
			t.Fatalf("newSession = %v, want %v", err, want)
		}
	}

	state.Writer().Emit(42)
	state.MarkBusy()
	swap(agent.ErrRunActive)
	if len(notices) != 0 {
		t.Errorf("notices = %q after a refused swap, want none", notices)
	}
	state.MarkIdle()
	swap(nil)
	if len(notices) != 1 || !strings.HasPrefix(notices[0], "session cur not saved: ") {
		t.Errorf("notices = %q, want one about the old session", notices)
	}

	state.Writer().Emit(42)
	if err := state.Writer().TakeErr(); err == nil {
		t.Fatal("TakeErr = nil, want the write error")
	}
	swap(nil)
	if len(notices) != 1 {
		t.Errorf("notices = %q, want nothing about an error the user already saw", notices)
	}
}

func TestResumeAndNewSession_MoveLock(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	state, curPath := activeState(t, cwd)

	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path}); err != nil {
		t.Fatalf("resumeSession: %v", err)
	}
	sessiontest.CheckLive(t, curPath, false)
	sessiontest.CheckLive(t, path, true)

	created := &createdFiles{}
	if _, err := newSession(state, home, cwd, created); err != nil {
		t.Fatalf("newSession: %v", err)
	}
	sessiontest.CheckLive(t, path, false)
	sessiontest.CheckLive(t, created.paths[0], true)
}

func TestResumeSession_ActiveSession(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	state, curPath := activeState(t, cwd)
	_, _, err := resumeSession(state, home, cwd, session.Listing{ID: "cur", Path: curPath})
	if err == nil || errors.Is(err, errSessionInUse) || !strings.Contains(err.Error(), "already open here") {
		t.Errorf("err = %v, want 'already open here'", err)
	}
	sessiontest.CheckLive(t, curPath, true)
}

func TestResumeSession_LoadErrorReleasesLock(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	addUnloadableLine(t, path)
	state, _ := activeState(t, cwd)
	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path}); err == nil {
		t.Fatal("resumeSession: err = nil, want the load error")
	}
	sessiontest.CheckLive(t, path, false)
	if state.Session().ID != "cur" {
		t.Errorf("active session = %q, want cur", state.Session().ID)
	}
}

func TestFinish_ReleasesLockAfterWriterClosed(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	a := &app{home: home, cwd: cwd, needsWizard: true, created: &createdFiles{}}
	if err := a.open(openOptions{id: "old1", silent: true}, io.Discard); err != nil {
		t.Fatalf("open: %v", err)
	}
	got := make(chan string, 1)
	go func() {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if _, live, err := session.ReadLock(path); err == nil && !live {
				data, _ := os.ReadFile(path)
				got <- string(data)
				return
			}
		}
		got <- ""
	}()
	const events = 60
	w := a.state.Writer()
	for range events {
		w.Emit(session.Warning{Message: strings.Repeat("x", 200_000)})
	}
	a.finish("exit", io.Discard)

	text := <-got
	if n := strings.Count(text, `"type":"warning"`); n != events {
		t.Errorf("%d warnings in the file when the lock became free, want %d", n, events)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, `"type":"session_end"`) {
		t.Errorf("last line = %.80s, want session_end", last)
	}
}

func TestOpenSession_ResumeSkipsBlankOpenSession(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	start := session.SessionStart{ID: "blank1", CWD: cwd, StartedAt: time.Now().UTC()}
	blank := session.SessionPath(home, cwd, start.ID, start.StartedAt)
	w := sessiontest.OpenWriter(t, blank)
	w.Emit(start)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	holdLock(t, blank, session.LockForeground)

	got, err := findSaved(home, cwd, "")
	if err != nil || got != path {
		t.Errorf("findSaved = %q, %v; want %q", got, err, path)
	}
	saved, err := os.ReadFile(blank)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blank, append(saved, `{"type":"model_change","ts"`...), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := findSaved(home, cwd, ""); err != nil || got != path {
		t.Errorf("findSaved with a half-written last line = %q, %v; want %q", got, err, path)
	}
	if got, err := findSaved(home, cwd, "blank1"); err != nil || got != blank {
		t.Errorf("findSaved(blank1) = %q, %v; want %q", got, err, blank)
	}
	holdLock(t, path, session.LockForeground)
	if got, err := findSaved(home, cwd, ""); err != nil || got != path {
		t.Errorf("findSaved with old1 open = %q, %v; want %q", got, err, path)
	}
}

func TestOpenSession_ResumeWithNoSessionsStartsNew(t *testing.T) {
	a := &app{home: t.TempDir(), cwd: t.TempDir(), created: &createdFiles{}}
	if err := a.openSession(openOptions{resume: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	t.Cleanup(func() { _ = a.writer.Close(); a.lock.ReleaseOrLog() })
	if a.sess == nil || a.resumed || len(a.created.paths) != 1 {
		t.Errorf("sess %v, resumed %v, created %v; want one new session", a.sess, a.resumed, a.created.paths)
	}
}

func TestLockFailure_NoLocksNamesTheCause(t *testing.T) {
	dir := filepath.Join("net", "home", ".gohome", "sessions", "x")
	err := lockFailure(filepath.Join(dir, "a.jsonl"), session.ErrNoLocks)
	if !errors.Is(err, session.ErrNoLocks) || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "local disk") {
		t.Errorf("err = %v", err)
	}
	other := errors.New("boom")
	if got := lockFailure("/x/a.jsonl", other); got != other {
		t.Errorf("other error = %v, want it unchanged", got)
	}
}

func TestResumeAndNewSession_RefusedDuringARun(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	state, curPath := activeState(t, cwd)
	writer := state.Writer()
	state.MarkBusy()

	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path}); !errors.Is(err, agent.ErrRunActive) {
		t.Errorf("resumeSession = %v, want ErrRunActive", err)
	}
	created := &createdFiles{}
	if _, err := newSession(state, home, cwd, created); !errors.Is(err, agent.ErrRunActive) {
		t.Errorf("newSession = %v, want ErrRunActive", err)
	}

	if state.Session().ID != "cur" || state.Writer() != writer {
		t.Errorf("active session = %q, want cur with its writer", state.Session().ID)
	}
	sessiontest.CheckLive(t, curPath, true)
	sessiontest.CheckLive(t, path, false)
	sessiontest.CheckLive(t, created.paths[0], false)

	created.removeBlank(state.SessionLock())
	for _, p := range []string{created.paths[0], session.LockPath(created.paths[0])} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is left over: %v", filepath.Base(p), err)
		}
	}
}
