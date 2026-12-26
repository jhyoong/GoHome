//go:build darwin || linux

package agent

import (
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
)

func openStalledWriter(t *testing.T) (w *session.Writer, unblock func()) {
	t.Helper()
	fifo := filepath.Join(t.TempDir(), "s.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	file, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	w = sessiontest.OpenWriter(t, fifo)
	unblock = sync.OnceFunc(func() { go func() { _, _ = io.Copy(io.Discard, file) }() })
	t.Cleanup(unblock)
	w.Emit(session.Warning{Message: string(make([]byte, 1<<20))})
	return w, unblock
}

func TestStalledFileDoesNotBlockTheState(t *testing.T) {
	w, unblock := openStalledWriter(t)
	models := []ModelSettings{{Name: "a", ConfigName: "a"}, {Name: "b", ConfigName: "b"}}
	st := NewSessionState(session.NewSession("s1", t.TempDir(), "m", "ep"), w, nil)

	switched := make(chan struct{})
	go func() {
		defer close(switched)
		for i := range 200 {
			st.SetClientAndModel(nil, models[i%2])
		}
		st.cutFile(w, 0, models[0])
	}()
	timeout := time.After(20 * time.Second)
	select {
	case <-switched:
	case <-timeout:
		t.Error("a model switch or a cut waited for the session file")
	}

	read := make(chan struct{})
	go func() {
		defer close(read)
		if _, ms := st.ClientAndModel(); ms != models[1] {
			t.Errorf("model = %+v, want %+v", ms, models[1])
		}
	}()
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		t.Error("a reader of the state waited for the session file")
	}
	unblock()
	<-switched
	<-read
}
