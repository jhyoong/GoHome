//go:build unix

package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// startBlockedSwap starts a swap from session s1 to a new session s2 while
// the agent is idle, and returns once the swap holds swapMu. The new file is
// a FIFO, so the swap blocks while it opens the file. unblock opens the read
// end and waits for the swap. It also runs at cleanup, so a failed check
// never leaves the swap blocked.
func startBlockedSwap(t *testing.T) (st *SessionState, unblock func()) {
	t.Helper()
	dir := t.TempDir()
	fifo := filepath.Join(dir, "new.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	st = NewSessionState(session.NewSession("s1", dir, "m", "ep"), openTestWriter(t), &fakeStateClient{name: "a"})

	var swapErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		swapErr = st.Swap("new s2", SwapTarget{Session: session.NewSession("s2", dir, "m", "ep"), Path: fifo, New: true})
	}()

	var once sync.Once
	unblock = func() {
		once.Do(func() {
			// A read end opened with O_NONBLOCK never waits for a writer,
			// and it lets the swap's open finish.
			r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Errorf("open the read end: %v", err)
				return
			}
			<-done
			if swapErr != nil {
				t.Errorf("Swap: %v", swapErr)
			}
			// The few lines written fit in the pipe buffer, so nothing
			// has to read them. Close the writer before the read end.
			_ = st.Writer().Close()
			_ = r.Close()
		})
	}
	t.Cleanup(unblock)

	// Wait until the swap holds swapMu.
	for st.swapMu.TryLock() {
		st.swapMu.Unlock()
		select {
		case <-done:
			t.Fatalf("Swap returned before it blocked: %v", swapErr)
		default:
		}
		runtime.Gosched()
	}
	return st, unblock
}

// TestSwapFileOpenDoesNotBlockReaders checks that a swap opens the new
// session file without holding the state lock, so readers such as Turn do
// not wait for it.
func TestSwapFileOpenDoesNotBlockReaders(t *testing.T) {
	st, unblock := startBlockedSwap(t)

	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = st.ClientAndModel()
	}()
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		t.Error("ClientAndModel waited for the swap's file open")
	}

	unblock()
	<-read
	if got := st.Session().ID; got != "s2" {
		t.Errorf("session = %q, want s2", got)
	}
}

// TestMarkBusyWaitsForSwap checks ADR-017 with the file I/O out of the lock
// (ADR-024): a swap that started while the agent was idle finishes before a
// run starts.
func TestMarkBusyWaitsForSwap(t *testing.T) {
	st, unblock := startBlockedSwap(t)

	busy := make(chan struct{})
	go func() {
		defer close(busy)
		st.MarkBusy()
	}()
	select {
	case <-busy:
		t.Error("MarkBusy returned while a swap was being applied")
	case <-time.After(50 * time.Millisecond):
	}

	unblock()
	<-busy
	if got := st.Session().ID; got != "s2" {
		t.Errorf("session = %q, want s2 (the swap must not be queued)", got)
	}
}
