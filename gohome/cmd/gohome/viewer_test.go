package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

// watched is a session "old1" that a test runs in the background, and the
// viewer side of it.
type watched struct {
	*runWatch
	t         *testing.T
	lock      *session.Lock
	signalled []int // the pids that stop sent SIGINT to
}

// watchSession writes a session with a message and events. mode is the lock
// that another process holds, or "" for none.
func watchSession(t *testing.T, mode session.LockMode, events ...any) *watched {
	t.Helper()
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	w := &watched{t: t, runWatch: newRunWatch(home, cwd, path)}
	w.interrupt = func(pid int) error { w.signalled = append(w.signalled, pid); return nil }
	w.append(path, events...)
	w.hold(mode)
	return w
}

// hold releases the lock and takes it again in mode, unless mode is "".
func (w *watched) hold(mode session.LockMode) {
	w.t.Helper()
	_ = w.lock.Release()
	w.lock = nil
	if mode == "" {
		return
	}
	info := session.LockInfo{PID: 4321, Mode: mode}
	if mode == session.LockBackground {
		info.Policy = "park"
	}
	w.lock = sessiontest.HoldLock(w.t, w.path, info)
}

func (w *watched) append(path string, events ...any) {
	w.t.Helper()
	out := sessiontest.OpenWriter(w.t, path)
	for _, ev := range events {
		out.Emit(ev)
	}
	if err := out.Close(); err != nil {
		w.t.Fatalf("Close: %v", err)
	}
}

// child appends events to the file of the subagent of call s1.
func (w *watched) child(events ...any) {
	w.t.Helper()
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	path := session.SessionPath(w.home, w.cwd, "old1-sub-1", at)
	if _, err := os.Stat(path); err != nil {
		events = append([]any{session.SessionStart{ID: "old1-sub-1", ParentID: "old1", ParentToolUseID: "s1", Depth: 1, CWD: w.cwd, StartedAt: at}}, events...)
	}
	w.append(path, events...)
}

func (w *watched) poll() tui.ViewerStatus {
	w.t.Helper()
	st, err := w.status()
	if err != nil {
		w.t.Fatalf("status: %v", err)
	}
	return st
}

// want polls and checks the answer.
func (w *watched) want(state tui.ViewerState, changed, takeOver bool) tui.ViewerStatus {
	w.t.Helper()
	st := w.poll()
	if st.State != state || st.Changed != changed || st.TakeOver != takeOver {
		w.t.Errorf("state %q, changed %v, take over %v; want %q, %v, %v", st.State, st.Changed, st.TakeOver, state, changed, takeOver)
	}
	return st
}

// shellCall and subagentCall are assistant messages with one tool call.
func shellCall(id, command string) session.AssistantMessage {
	return session.AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "shell",
		InputJSON: `{"command":"` + command + `"}`}}}
}

func subagentCall(id string) session.AssistantMessage {
	return session.AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "subagent", InputJSON: `{"task":"look"}`}}}
}

func userText(text string) session.UserMessage {
	return session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

// lastResult is the text of the last tool result in h, or "" when h ends with
// another message.
func lastResult(h []common.Message) string {
	last := h[len(h)-1]
	if last.Role != common.RoleTool {
		return ""
	}
	return last.Content[len(last.Content)-1].ResultText
}

func TestViewerStatus_RunningWhenLocked(t *testing.T) {
	call := shellCall("t1", "make")
	call.Usage = &common.Usage{InputTokens: 1200, OutputTokens: 34}
	w := watchSession(t, session.LockBackground, call)
	st := w.want(tui.ViewerRunning, true, false)
	if st.PID != 4321 || st.Policy != "park" || st.Usage != *call.Usage {
		t.Errorf("pid %d, policy %q, usage %+v", st.PID, st.Policy, st.Usage)
	}
	if got := lastResult(st.History); got != "" {
		t.Errorf("the call at work has the result %q", got)
	}
	info, err := os.Stat(w.path)
	if err != nil || !st.LastActivity.Equal(info.ModTime()) {
		t.Errorf("last activity %v, want %v (err %v)", st.LastActivity, info.ModTime(), err)
	}
}

func TestViewerStatus_ParkedWhenLockedAndParked(t *testing.T) {
	w := watchSession(t, session.LockBackground, shellCall("t1", "rm -rf build/"), session.Parked{ToolUseID: "t1"})
	if st := w.want(tui.ViewerParked, true, false); st.ParkedCall != "shell: rm -rf build/" {
		t.Errorf("parked call = %q", st.ParkedCall)
	}
	// The process ends.
	w.append(w.path, session.SessionEnd{Reason: "parked"})
	w.hold("")
	w.want(tui.ViewerParked, true, true)
}

// The parked event of a parent stays pending while its resumed subagent works.
func TestViewerStatus_ParkedInSubagent(t *testing.T) {
	w := watchSession(t, session.LockBackground, subagentCall("s1"), session.Parked{ToolUseID: "s1", ChildID: "old1-sub-1"})
	w.child(userText("look"), shellCall("t1", "make"), session.Parked{ToolUseID: "t1"}, session.SessionEnd{Reason: "parked"})
	if st := w.want(tui.ViewerParked, true, false); st.ParkedCall != "shell: make" {
		t.Errorf("parked call = %q, want the one of the subagent", st.ParkedCall)
	}
	w.child(session.Approval{ToolUseID: "t1", Outcome: "allow_once"})
	st := w.want(tui.ViewerRunning, true, false)
	if len(st.Children) != 1 || st.Children[0].EndReason != "" {
		t.Errorf("children = %+v, want one that runs", st.Children)
	}
	if st.ParkedCall != "" {
		t.Errorf("parked call = %q, want none", st.ParkedCall)
	}
	w.hold("") // killed
	w.want(tui.ViewerLost, true, true)
}

func TestViewerStatus_FinishedTakesOver(t *testing.T) {
	w := watchSession(t, "", session.SessionEnd{Reason: "background_done"})
	w.want(tui.ViewerFinished, true, true)
}

func TestViewerStatus_LostWhenNoSessionEnd(t *testing.T) {
	w := watchSession(t, "", shellCall("t1", "make"), session.ToolResult{ToolUseID: "t1", Content: "ok"})
	w.want(tui.ViewerLost, true, true)
}

// A killed process changes no file. The repaired history must still be shown.
func TestViewerStatus_KilledIsAChange(t *testing.T) {
	w := watchSession(t, session.LockBackground, shellCall("t1", "make"))
	w.want(tui.ViewerRunning, true, false)
	w.want(tui.ViewerRunning, false, false)
	w.hold("")
	if st := w.want(tui.ViewerLost, true, true); !strings.HasPrefix(lastResult(st.History), "skipped") {
		t.Errorf("history = %+v, want the call as skipped", st.History)
	}
	w.want(tui.ViewerLost, false, true)
}

func TestViewerStatus_ChangedOnlyWhenNewer(t *testing.T) {
	w := watchSession(t, session.LockBackground)
	w.want(tui.ViewerRunning, true, false)
	first := w.want(tui.ViewerRunning, false, false)

	// Only the time: an unloadable file shows that nothing is loaded when
	// nothing changed, and that the activity time is new.
	later := first.LastActivity.Add(time.Second)
	if err := os.Chtimes(w.path, later, later); err != nil {
		t.Fatal(err)
	}
	if st := w.want(tui.ViewerRunning, true, false); !st.LastActivity.Equal(later) {
		t.Errorf("last activity = %v, want %v", st.LastActivity, later)
	}
	data := readText(t, w.path)
	if err := os.WriteFile(w.path, []byte(strings.Repeat("x", len(data))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(w.path, later, later); err != nil {
		t.Fatal(err)
	}
	w.want(tui.ViewerRunning, false, false)

	if err := os.WriteFile(w.path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	w.want(tui.ViewerRunning, true, false)
	w.child(userText("look"))
	if st := w.want(tui.ViewerRunning, true, false); len(st.Children) != 1 {
		t.Errorf("%d children, want 1", len(st.Children))
	}
}

// After an error the next poll loads the files again, because the viewer
// drops the answer that came with the error.
func TestViewerStatus_ErrorIsNotRecorded(t *testing.T) {
	w := watchSession(t, session.LockBackground)
	w.poll()
	good := readText(t, w.path)
	addUnloadableLine(t, w.path)
	for range 2 {
		if _, err := w.status(); err == nil {
			t.Fatal("no error for a file that does not load")
		}
	}
	if err := os.WriteFile(w.path, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	w.append(w.path, userText("next"))
	if st := w.want(tui.ViewerRunning, true, false); len(st.History) != 2 {
		t.Errorf("%d messages, want 2", len(st.History))
	}
	if err := os.Remove(w.path); err != nil {
		t.Fatal(err)
	}
	if _, err := w.status(); err == nil {
		t.Error("no error for a missing file")
	}
}

// A session that no background run has any more and that does not load is
// taken over, so that opening it reports the error. The viewer would else wait
// for ever.
func TestViewerStatus_UnloadableTakesOver(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, path string){
		"does not load": addUnloadableLine,
		"missing": func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, mode := range []session.LockMode{"", session.LockForeground} {
			t.Run(name+", lock "+string(mode), func(t *testing.T) {
				w := watchSession(t, session.LockBackground)
				w.poll()
				spoil(t, w.path)
				if _, err := w.status(); err == nil {
					t.Error("no error while the run goes on")
				}
				w.hold(mode)
				for range 2 {
					if st, err := w.status(); err != nil || !st.TakeOver || st.State == tui.ViewerRunning {
						t.Errorf("state %q, take over %v, err %v; want a take-over", st.State, st.TakeOver, err)
					}
				}
			})
		}
	}
}

// The process then ends with the error of the normal open.
func TestViewer_TakeOverUnloadableExits(t *testing.T) {
	userHome, cwd := t.TempDir(), t.TempDir()
	writeGlobalSettings(t, userHome, testSettings)
	path := savedSession(t, filepath.Join(userHome, ".gohome"), cwd)
	addUnloadableLine(t, path)
	lock := sessiontest.HoldLock(t, path, session.LockInfo{PID: 4321, Mode: session.LockBackground})
	a, err := newApp(appOptions{userHome: userHome, cwd: cwd, open: openOptions{id: "old1"}})
	if err != nil || a.viewerPath == "" {
		t.Fatalf("newApp: %v, want a viewer", err)
	}
	lock.ReleaseOrLog()
	code := 0
	out := captureStderr(t, func() { code = runTUI(a, false, false) })
	if code != exitError || !strings.Contains(out, "gohome: cannot resume: ") {
		t.Errorf("exit code %d, stderr %q; want %d and the load error", code, out, exitError)
	}
}

// A foreground lock means that another process has taken the session over.
func TestViewerStatus_ForegroundTakesOver(t *testing.T) {
	w := watchSession(t, session.LockBackground, shellCall("t1", "make"))
	w.want(tui.ViewerRunning, true, false)
	w.hold(session.LockForeground)
	w.want(tui.ViewerFinished, true, true)
	// It can go to the background again while a confirmation is open here.
	w.hold(session.LockBackground)
	w.want(tui.ViewerRunning, true, false)
}

// stop signals only a live background run, and the pid in the lock now.
func TestViewerStop(t *testing.T) {
	for _, c := range []struct {
		name    string
		mode    session.LockMode
		pid     int
		wantErr bool
		want    []int
	}{
		{"background", session.LockBackground, 99, false, []int{99}},
		{"ended", "", 0, false, nil},
		{"taken over", session.LockForeground, 99, true, nil},
		{"no pid", session.LockBackground, 0, true, nil},
		{"all processes", session.LockBackground, -1, true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := watchSession(t, session.LockBackground)
			w.poll() // pid 4321
			w.hold(c.mode)
			if c.mode != "" {
				if err := w.lock.Update(session.LockInfo{PID: c.pid, Mode: c.mode}); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.stop(); (err != nil) != c.wantErr {
				t.Errorf("err = %v, want an error: %v", err, c.wantErr)
			}
			if len(w.signalled) != len(c.want) || (len(c.want) > 0 && w.signalled[0] != c.want[0]) {
				t.Errorf("signalled %v, want %v", w.signalled, c.want)
			}
		})
	}
}

// Stop runs after the key press. When another process took the session over
// in between, that process gets no signal.
func TestViewerStop_TakenOverAfterTheKeyPress(t *testing.T) {
	w := watchSession(t, session.LockBackground)
	m := tui.New(nil, "old1")
	m.StartViewer("old1", tui.ViewerCallbacks{Poll: w.status, Stop: w.stop}, w.poll())
	m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	_, stop := m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if stop == nil {
		t.Fatal("s, 1 returned no command")
	}
	w.hold(session.LockForeground)
	stop()
	if len(w.signalled) != 0 {
		t.Errorf("signalled %v, want none", w.signalled)
	}
}

func TestViewerQuitMessage(t *testing.T) {
	w := watchSession(t, session.LockBackground)
	if got, want := w.quitMessage(), "The run goes on in the background. Watch it again with: gohome --session old1"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	for _, mode := range []session.LockMode{"", session.LockForeground} {
		w.hold(mode)
		if got := w.quitMessage(); strings.Contains(got, "goes on") || !strings.Contains(got, "gohome --session old1") {
			t.Errorf("lock %q: message = %q", mode, got)
		}
	}
}

// captureStderr returns what f writes to stderr.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = stderr }()
	f()
	_ = w.Close()
	out, _ := io.ReadAll(r)
	_ = r.Close()
	return string(out)
}

// newApp makes no state for a session that runs in the background, so nothing
// of it can be written. When another process has taken the session over by the
// time the viewer ends, runTUI says so and exits.
func TestViewer_TakeOverLostRaceExits(t *testing.T) {
	userHome, cwd := t.TempDir(), t.TempDir()
	writeGlobalSettings(t, userHome, testSettings)
	path := savedSession(t, filepath.Join(userHome, ".gohome"), cwd)
	lock := sessiontest.HoldLock(t, path, session.LockInfo{PID: 4321, Mode: session.LockBackground, Policy: "park"})
	a, err := newApp(appOptions{userHome: userHome, cwd: cwd, open: openOptions{resume: true}})
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	if a.viewerPath == "" || a.state != nil || a.writer != nil {
		t.Fatalf("viewer %q, state %v, writer %v; want only a viewer", a.viewerPath, a.state, a.writer)
	}
	if err := lock.Update(session.LockInfo{PID: 5678, Mode: session.LockForeground}); err != nil {
		t.Fatal(err)
	}
	files := func() string { return readText(t, path) + readText(t, session.LockPath(path)) }
	before := files()
	code := 0
	out := captureStderr(t, func() { code = runTUI(a, false, false) })
	if code != exitError || !strings.Contains(out, "session old1 is open in another gohome process (pid 5678)") {
		t.Errorf("exit code %d, stderr %q; want %d and the pid", code, out, exitError)
	}
	if files() != before {
		t.Error("the session or lock file was changed")
	}
}

// A session that --resume picked and another process has open: the message
// says how to open another one, and nothing is opened or changed.
func TestOpenSession_ResumeInUseHint(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	path := savedSession(t, home, cwd)
	holdLock(t, path, session.LockForeground)
	before := readText(t, path)
	for _, o := range []openOptions{{resume: true}, {id: "old1"}} {
		a := &app{home: home, cwd: cwd, created: &createdFiles{}}
		err := a.openSession(o, io.Discard)
		if !errors.Is(err, errSessionInUse) || !strings.Contains(err.Error(), "session old1 is open in another gohome process (pid 4321)") {
			t.Errorf("%+v: err = %v", o, err)
		}
		if got := strings.Contains(err.Error(), "--session <id>"); got != o.resume {
			t.Errorf("%+v: hint shown %v, want %v (%v)", o, got, o.resume, err)
		}
		if a.sess != nil || a.writer != nil || a.viewerPath != "" {
			t.Errorf("%+v: sess %v, writer %v, viewer %q; want none", o, a.sess, a.writer, a.viewerPath)
		}
		if readText(t, path) != before {
			t.Errorf("%+v: the session file was changed", o)
		}
	}
}

// The pid of a lock from another host or container can be any process here.
func TestViewerStop_OtherHost(t *testing.T) {
	w := watchSession(t, "")
	w.lock = sessiontest.HoldLock(t, w.path, session.LockInfo{PID: 4321, Mode: session.LockBackground, Policy: "park", Host: "elsewhere.invalid"})
	err := w.stop()
	if err == nil || !strings.Contains(err.Error(), "elsewhere.invalid") || !strings.Contains(err.Error(), "4321") {
		t.Errorf("err = %v, want one that names the host and the pid", err)
	}
	if len(w.signalled) != 0 {
		t.Errorf("signalled %v, want none", w.signalled)
	}
}
