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

// savedSession writes the session "old1" for cwd under home and returns its
// file path.
func savedSession(t *testing.T, home, cwd string) string {
	t.Helper()
	start := session.SessionStart{ID: "old1", CWD: cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	writeSession(t, home, cwd, start, "first")
	return session.SessionPath(home, cwd, start.ID, start.StartedAt)
}

// holdLock takes the lock of the session at path in mode, as another gohome
// process would, until the test ends.
func holdLock(t *testing.T, path string, mode session.LockMode) {
	t.Helper()
	l, err := session.TryLock(path, session.LockInfo{PID: 4321, Mode: mode})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = l.Release() })
}

// checkLive checks whether some process holds the lock of the session at path.
func checkLive(t *testing.T, path string, want bool) {
	t.Helper()
	if _, live, err := session.ReadLock(path); err != nil || live != want {
		t.Errorf("lock of %s: live = %v (err %v), want %v", filepath.Base(path), live, err, want)
	}
}

// addUnloadableLine makes the saved session at path fail to load, but keeps
// it in the session list: a later session_start line has no startedAt.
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
	if err := a.openSession(openOptions{}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	path := a.created.paths[0]
	info, live, err := session.ReadLock(path)
	if err != nil || !live || info.Mode != session.LockForeground || info.PID != os.Getpid() {
		t.Errorf("lock = %+v, live %v, err %v; want a live foreground lock of this process", info, live, err)
	}
	if err := a.startState(); err != nil {
		t.Fatal(err)
	}
	a.finish("exit", io.Discard)
	checkLive(t, path, false)
	// The session was blank, so its lock file goes with it.
	for _, p := range []string{path, session.LockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind (err %v)", filepath.Base(p), err)
		}
	}
}

func TestOpenSession_ResumedLockIsReleased(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	a := &app{home: home, cwd: cwd, needsWizard: true, created: &createdFiles{}}
	if err := a.openSession(openOptions{id: "old1", silent: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	checkLive(t, path, true)
	if err := a.startState(); err != nil {
		t.Fatal(err)
	}
	a.finish("exit", io.Discard)
	checkLive(t, path, false)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("session file: %v", err)
	}
}

func TestOpenSession_RefusesForegroundLocked(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	holdLock(t, path, session.LockForeground)
	before := readText(t, path)

	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	err := a.openSession(openOptions{id: "old1"}, io.Discard)
	if !errors.Is(err, errSessionInUse) || !strings.Contains(err.Error(), "4321") {
		t.Errorf("err = %v, want errSessionInUse with the pid", err)
	}
	if a.sess != nil || a.writer != nil || a.viewer != nil {
		t.Errorf("sess %v, writer %v, viewer %v; want none", a.sess, a.writer, a.viewer)
	}
	if readText(t, path) != before {
		t.Error("the session file was changed")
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
	if a.viewer == nil || a.viewer.Path != path || a.viewer.Info.PID != 4321 {
		t.Errorf("viewer = %+v, want path %s and pid 4321", a.viewer, path)
	}
	if a.writer != nil || a.sess != nil || a.lock != nil {
		t.Errorf("writer %v, sess %v, lock %v; want none", a.writer, a.sess, a.lock)
	}
}

// A session that cannot be loaded frees the lock taken for it.
func TestOpenSession_LoadErrorReleasesLock(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	addUnloadableLine(t, path)

	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	if err := a.openSession(openOptions{id: "old1"}, io.Discard); err == nil {
		t.Fatal("openSession: err = nil, want the load error")
	}
	checkLive(t, path, false)
}

const testSettings = `{"defaultModel": "main", "modelConfig": {
  "main": {"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "m", "contextWindow": 1000}}}`

// Headless mode refuses a session another process has, in either mode, and
// does not touch its file. main prints the error after "gohome: ".
func TestHeadless_RefusesLockedSession(t *testing.T) {
	for _, mode := range []session.LockMode{session.LockForeground, session.LockBackground} {
		t.Run(string(mode), func(t *testing.T) {
			userHome, cwd := t.TempDir(), t.TempDir()
			writeGlobalSettings(t, userHome, testSettings)
			path := savedSession(t, filepath.Join(userHome, ".gohome"), cwd)
			holdLock(t, path, mode)
			before := readText(t, path)

			a, err := newApp(appOptions{userHome: userHome, cwd: cwd, headless: true, open: openOptions{id: "old1", silent: true}})
			if err == nil || !strings.Contains(err.Error(), "open in another gohome") {
				t.Errorf("app %v, err = %v, want an 'open in another gohome' error", a, err)
			}
			if readText(t, path) != before {
				t.Error("the session file was changed")
			}
		})
	}
}

// The TUI does not open a session that runs in the background: newApp makes
// no state for it, and runTUI says where it runs and exits.
func TestRunTUI_BackgroundSession(t *testing.T) {
	userHome, cwd := t.TempDir(), t.TempDir()
	writeGlobalSettings(t, userHome, testSettings)
	path := savedSession(t, filepath.Join(userHome, ".gohome"), cwd)
	holdLock(t, path, session.LockBackground)
	before := readText(t, path)

	a, err := newApp(appOptions{userHome: userHome, cwd: cwd, open: openOptions{id: "old1"}})
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	if a.viewer == nil || a.state != nil {
		t.Fatalf("viewer %v, state %v; want a viewer and no state", a.viewer, a.state)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	code := runTUI(a, false, false)
	os.Stderr = stderr
	_ = w.Close()
	out, _ := io.ReadAll(r)
	_ = r.Close()
	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	if !strings.Contains(string(out), "running in the background") || !strings.Contains(string(out), "4321") {
		t.Errorf("stderr = %q, want the background message with the pid", out)
	}
	if readText(t, path) != before {
		t.Error("the session file was changed")
	}
}

// activeState returns a state on a new session "cur" with its own locked
// file, and that file's path.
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
	checkLive(t, curPath, true)
}

// The lock moves with the active session on /resume and /new.
func TestResumeAndNewSession_MoveLock(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	state, curPath := activeState(t, cwd)

	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path}); err != nil {
		t.Fatalf("resumeSession: %v", err)
	}
	checkLive(t, curPath, false)
	checkLive(t, path, true)

	created := &createdFiles{}
	if _, err := newSession(state, home, cwd, created); err != nil {
		t.Fatalf("newSession: %v", err)
	}
	checkLive(t, path, false)
	checkLive(t, created.paths[0], true)
}

func TestResumeSession_ActiveSession(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	state, curPath := activeState(t, cwd)
	_, _, err := resumeSession(state, home, cwd, session.Listing{ID: "cur", Path: curPath})
	if err == nil || errors.Is(err, errSessionInUse) || !strings.Contains(err.Error(), "already open here") {
		t.Errorf("err = %v, want 'already open here'", err)
	}
	checkLive(t, curPath, true)
}

func TestResumeSession_LoadErrorReleasesLock(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	addUnloadableLine(t, path)
	state, _ := activeState(t, cwd)
	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "old1", Path: path}); err == nil {
		t.Fatal("resumeSession: err = nil, want the load error")
	}
	checkLive(t, path, false)
	if state.Session().ID != "cur" {
		t.Errorf("active session = %q, want cur", state.Session().ID)
	}
}

// The lock is free only once the session file is complete: whoever takes it
// next must see every event, session_end included.
func TestFinish_ReleasesLockAfterWriterClosed(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	a := &app{home: home, cwd: cwd, needsWizard: true, created: &createdFiles{}}
	if err := a.openSession(openOptions{id: "old1", silent: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	if err := a.startState(); err != nil {
		t.Fatal(err)
	}
	// The file as it is at the moment the lock is free. ReadLock does not wait
	// for a held lock, unlike TryLock.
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
	// Enough large events to keep the writer busy after finish has started.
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
