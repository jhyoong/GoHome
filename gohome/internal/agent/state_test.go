package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type fakeStateClient struct {
	name string
}

func (c *fakeStateClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent)
	close(ch)
	return ch, nil
}

func openTestWriter(t *testing.T) *session.Writer {
	t.Helper()
	return sessiontest.OpenWriter(t, t.TempDir()+"/test.jsonl")
}

// swapFixture is a state on session s1, saved to oldPath, and a new session
// s2 with its file path.
type swapFixture struct {
	st      *SessionState
	oldPath string
	target  SwapTarget
}

func newSwapFixture(t *testing.T) swapFixture {
	t.Helper()
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "s1.jsonl")
	st := NewSessionState(session.NewSession("s1", dir, "m", "ep"), sessiontest.OpenWriter(t, oldPath), nil)
	target := SwapTarget{Session: session.NewSession("s2", dir, "m", "ep"), Path: filepath.Join(dir, "s2.jsonl"), New: true}
	t.Cleanup(func() { _ = st.Writer().Close() })
	return swapFixture{st: st, oldPath: oldPath, target: target}
}

// readFile returns the text of the file at path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// checkSwapped checks that f.st uses session s2 and its file, and that the
// old file ended with a switch.
func (f swapFixture) checkSwapped(t *testing.T) {
	t.Helper()
	if got := f.st.Session().ID; got != "s2" {
		t.Errorf("session = %q, want s2", got)
	}
	if !strings.Contains(readFile(t, f.oldPath), `"reason":"switch"`) {
		t.Errorf("old file has no session_end switch:\n%s", readFile(t, f.oldPath))
	}
	if err := f.st.Writer().Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, f.target.Path), `"type":"session_start"`) {
		t.Errorf("new file has no session_start:\n%s", readFile(t, f.target.Path))
	}
}

func TestSwapWhileIdle(t *testing.T) {
	f := newSwapFixture(t)
	if err := f.st.Swap("new s2", f.target); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	f.checkSwapped(t)
}

func TestSwapWhileBusy(t *testing.T) {
	f := newSwapFixture(t)
	f.st.MarkBusy()

	if err := f.st.Swap("new s2", f.target); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if got := f.st.Session().ID; got != "s1" {
		t.Errorf("session should still be s1 while busy, got %q", got)
	}
	if _, err := os.Stat(f.target.Path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("queued swap opened the new file: %v", err)
	}
}

func TestDrainPendingExecutesSwap(t *testing.T) {
	f := newSwapFixture(t)
	f.st.MarkBusy()
	_ = f.st.Swap("new s2", f.target)
	f.st.MarkIdle()

	tag, err := f.st.DrainPending()
	if err != nil {
		t.Fatalf("drain error: %v", err)
	}
	if tag != "new s2" {
		t.Errorf("tag = %q, want %q", tag, "new s2")
	}
	f.checkSwapped(t)
}

func TestDrainPendingNoop(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	tag, err := st.DrainPending()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "" {
		t.Errorf("expected empty tag, got %q", tag)
	}
}

// A failed open must leave the old writer in use, so the current session
// keeps being saved.
func TestSwapError(t *testing.T) {
	f := newSwapFixture(t)
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.target.Path = filepath.Join(blocker, "s2.jsonl") // parent is a file

	if err := f.st.Swap("new s2", f.target); err == nil {
		t.Fatal("Swap: want an error for a bad path")
	}
	if got := f.st.Session().ID; got != "s1" {
		t.Errorf("session = %q, want s1 after a failed swap", got)
	}
	f.st.Writer().Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "still saved"}}})
	if err := f.st.Writer().Close(); err != nil {
		t.Fatal(err)
	}
	data := readFile(t, f.oldPath)
	if !strings.Contains(data, "still saved") || strings.Contains(data, "session_end") {
		t.Errorf("old file after a failed swap:\n%s", data)
	}
}

func TestSetModelSettingsUpdatesSession(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "m", "ep")
	w := openTestWriter(t)
	st := NewSessionState(sess, w, nil)

	want := ModelSettings{Name: "m2", ConfigName: "cfg-new", MaxTokens: 100, Thinking: common.ThinkingModeBudget, ThinkingBudget: 50, ReasoningEffort: "high"}
	st.SetModelSettings(want)
	if got := st.ModelSettings(); got != want {
		t.Errorf("ModelSettings = %+v, want %+v", got, want)
	}
	if got := st.Session().ModelConfig; got != "cfg-new" {
		t.Errorf("session ModelConfig = %q, want cfg-new", got)
	}
	if got := st.Session().Model; got != "m2" {
		t.Errorf("session Model = %q, want m2", got)
	}
}

// A resumed session run with a different model records the change, so
// loading the file again gives the current model.
func TestSetModelSettingsRecordsModelChange(t *testing.T) {
	path := t.TempDir() + "/s.jsonl"
	w := sessiontest.OpenWriter(t, path)
	w.Emit(session.SessionStart{ID: "s1", CWD: "/tmp", Model: "old", ModelConfig: "old-cfg", StartedAt: time.Now()})
	st := NewSessionState(session.NewSession("s1", "/tmp", "old", "old-cfg"), w, nil)

	st.SetModelSettings(ModelSettings{Name: "old", ConfigName: "old-cfg"}) // unchanged
	st.SetModelSettings(ModelSettings{Name: "new", ConfigName: "new-cfg"})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"type":"model_change"`); n != 1 {
		t.Fatalf("model_change records = %d, want 1:\n%s", n, data)
	}
	sess, err := session.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if sess.Model != "new" || sess.ModelConfig != "new-cfg" {
		t.Errorf("loaded model = %q/%q, want new/new-cfg", sess.Model, sess.ModelConfig)
	}
}

func TestSetModelSettingsGuarded(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st.SetModelSettings(ModelSettings{Name: "new-model"})
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = st.ModelSettings()
		}()
	}
	wg.Wait()
}

// TestClientAndModelPaired checks that a reader never sees the client of one
// model with the model name of another while a /model switch runs.
func TestClientAndModelPaired(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "a", "ep")
	st := NewSessionState(sess, nil, &fakeStateClient{name: "a"})
	st.SetModelSettings(ModelSettings{Name: "a"})

	ca := &fakeStateClient{name: "a"}
	cb := &fakeStateClient{name: "b"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 2000 {
			if i%2 == 0 {
				st.SetClientAndModel(cb, ModelSettings{Name: "b"})
			} else {
				st.SetClientAndModel(ca, ModelSettings{Name: "a"})
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
		}
		c, ms := st.ClientAndModel()
		if c.(*fakeStateClient).name != ms.Name {
			t.Fatalf("client %q paired with model %q", c.(*fakeStateClient).name, ms.Name)
		}
	}
}

// TestSwapReplacesOlderPending checks the sequence of review R2 (follow-up
// 71): a swap applied at once replaces a swap queued before it, so the older
// one is not applied on top of it later.
func TestSwapReplacesOlderPending(t *testing.T) {
	f := newSwapFixture(t)
	dir := filepath.Dir(f.target.Path)
	older := SwapTarget{Session: session.NewSession("x", dir, "m", "ep"), Path: filepath.Join(dir, "x.jsonl"), New: true}

	f.st.MarkBusy()
	if err := f.st.Swap("resume x", older); err != nil {
		t.Fatalf("queued Swap: %v", err)
	}
	f.st.MarkIdle()
	if err := f.st.Swap("new s2", f.target); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	tag, err := f.st.DrainPending()
	if err != nil {
		t.Fatalf("DrainPending: %v", err)
	}
	if tag != "" {
		t.Errorf("DrainPending applied %q, want nothing", tag)
	}
	if _, err := os.Stat(older.Path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the older swap opened its file: %v", err)
	}
	f.checkSwapped(t)
}

// TestIdleBeforeRunDone checks that Run and CompactNow mark the agent idle
// before they send EventRunDone (follow-up 71). The TUI allows /new and
// /resume only after EventRunDone, so a swap made then must apply at once,
// not be queued behind the run.
func TestIdleBeforeRunDone(t *testing.T) {
	for _, name := range []string{"Run", "CompactNow"} {
		t.Run(name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{finalTurn("done")}}
			fe := &fakeRecorder{}
			a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
			sess.History = chat("hello")
			dir := t.TempDir()
			target := SwapTarget{Session: session.NewSession("next", dir, "m", "ep"), Path: filepath.Join(dir, "next.jsonl"), New: true}
			var active string
			fe.onEmit = func(ev Event) {
				if ev.Kind != EventRunDone {
					return
				}
				if err := a.State.Swap("new next", target); err != nil {
					t.Errorf("Swap: %v", err)
				}
				active = a.State.Session().ID
			}

			var err error
			if name == "Run" {
				err = a.Run(context.Background(), sess)
			} else {
				err = a.CompactNow(context.Background(), sess)
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if active != "next" {
				t.Errorf("session after a swap at RunDone = %q, want next (applied at once)", active)
			}
			t.Cleanup(func() { _ = a.State.Writer().Close() })
		})
	}
}

// lockPath takes the session lock at path. It is released when the test ends.
func lockPath(t *testing.T, path string) *session.Lock {
	t.Helper()
	l, err := session.TryLock(path, session.LockInfo{PID: os.Getpid(), Mode: session.LockForeground})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = l.Release() })
	return l
}

// checkLive checks whether some process holds the lock of the session at path.
func checkLive(t *testing.T, path string, want bool) {
	t.Helper()
	if _, live, err := session.ReadLock(path); err != nil || live != want {
		t.Errorf("lock of %s: live = %v (err %v), want %v", filepath.Base(path), live, err, want)
	}
}

// newLockedSwapFixture is newSwapFixture with both sessions locked.
func newLockedSwapFixture(t *testing.T) swapFixture {
	t.Helper()
	f := newSwapFixture(t)
	f.st.SetSessionLock(lockPath(t, f.oldPath))
	f.target.Lock = lockPath(t, f.target.Path)
	return f
}

// A queued swap keeps both locks until it is applied, because the old file is
// still written. After it the old lock is free and the new one is in use.
func TestSwapMovesLock(t *testing.T) {
	f := newLockedSwapFixture(t)
	f.st.MarkBusy()
	if err := f.st.Swap("new s2", f.target); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	checkLive(t, f.oldPath, true)
	checkLive(t, f.target.Path, true)

	f.st.MarkIdle()
	if _, err := f.st.DrainPending(); err != nil {
		t.Fatalf("DrainPending: %v", err)
	}
	checkLive(t, f.oldPath, false)
	checkLive(t, f.target.Path, true)
	if f.st.SessionLock() != f.target.Lock {
		t.Error("SessionLock is not the lock of the new session")
	}
	f.checkSwapped(t)
}

// A failed swap frees the target's lock and keeps the one in use.
func TestSwapErrorReleasesTargetLock(t *testing.T) {
	f := newLockedSwapFixture(t)
	old, targetPath := f.st.SessionLock(), f.target.Path
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.target.Path = filepath.Join(blocker, "s2.jsonl") // parent is a file

	if err := f.st.Swap("new s2", f.target); err == nil {
		t.Fatal("Swap: want an error for a bad path")
	}
	checkLive(t, targetPath, false)
	checkLive(t, f.oldPath, true)
	if f.st.SessionLock() != old {
		t.Error("SessionLock changed after a failed swap")
	}
}

// A queued swap that a newer one replaces frees its target's lock, whether
// the newer one is queued too or applied at once.
func TestSwapReleasesDroppedLock(t *testing.T) {
	for _, busy := range []bool{true, false} {
		f := newLockedSwapFixture(t)
		dir := filepath.Dir(f.target.Path)
		older := SwapTarget{Session: session.NewSession("x", dir, "m", "ep"), Path: filepath.Join(dir, "x.jsonl"), New: true}
		older.Lock = lockPath(t, older.Path)

		f.st.MarkBusy()
		if err := f.st.Swap("resume x", older); err != nil {
			t.Fatalf("queued Swap: %v", err)
		}
		if !busy {
			f.st.MarkIdle()
		}
		if err := f.st.Swap("new s2", f.target); err != nil {
			t.Fatalf("Swap: %v", err)
		}
		checkLive(t, older.Path, false)
		checkLive(t, f.target.Path, true)
		checkLive(t, f.oldPath, busy)
	}
}
