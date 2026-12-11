//go:build unix

package agent

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// startBlockedSwap starts a swap from session s1 to a new session s2 while
// the agent is idle. The new file is a FIFO, so the swap blocks while it
// opens the file. unblock opens the read end and waits for the swap.
func startBlockedSwap(t *testing.T) (st *SessionState, unblock func()) {
	t.Helper()
	dir := t.TempDir()
	fifo := filepath.Join(dir, "new.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	st = NewSessionState(session.NewSession("s1", dir, "m", "ep"), openTestWriter(t), &fakeStateClient{name: "a"})

	swapped := make(chan error, 1)
	go func() {
		swapped <- st.Swap("new s2", SwapTarget{Session: session.NewSession("s2", dir, "m", "ep"), Path: fifo, New: true})
	}()
	time.Sleep(50 * time.Millisecond) // let the swap reach the blocked open

	return st, func() {
		r, err := os.Open(fifo)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		go func() { _, _ = io.Copy(io.Discard, r) }()
		if err := <-swapped; err != nil {
			t.Fatalf("Swap: %v", err)
		}
		t.Cleanup(func() { _ = st.Writer().Close() })
	}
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

// TestMarkBusyWaitsForSwap checks ADR-017 with the file I/O out of the lock:
// a swap that started while the agent was idle finishes before a run starts.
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
