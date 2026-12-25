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
			r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Errorf("open the read end: %v", err)
				return
			}
			<-done
			if swapErr != nil {
				t.Errorf("Swap: %v", swapErr)
			}
			_ = st.Writer().Close()
			_ = r.Close()
		})
	}
	t.Cleanup(unblock)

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
