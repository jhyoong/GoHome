package session

import (
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const stuckAfter = 20 * time.Second

type stalledOut struct {
	out     io.Writer
	writing chan struct{}
	allow   chan struct{}
}

func (s *stalledOut) Write(p []byte) (int, error) {
	select {
	case s.writing <- struct{}{}:
	default:
	}
	<-s.allow
	return s.out.Write(p)
}

func stall(t *testing.T, w *Writer) (s *stalledOut, release func()) {
	t.Helper()
	w.Len()
	s = &stalledOut{out: w.f, writing: make(chan struct{}, 1), allow: make(chan struct{})}
	w.out = s
	release = sync.OnceFunc(func() { close(s.allow) })
	t.Cleanup(release)
	return s, release
}

func returns(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(stuckAfter):
		t.Fatalf("%s waited for the disk", what)
	}
}

func TestWriter_StalledDiskDoesNotBlockSenders(t *testing.T) {
	const events = 1000
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.Emit(start("s"))
	n := w.Len()
	s, release := stall(t, w)
	w.Emit(userEv("removed"))
	<-s.writing

	var want []common.Message
	returns(t, "Emit", func() {
		for i := range events {
			w.Emit(userEv(fmt.Sprintf("removed %d", i)))
		}
	})
	returns(t, "Truncate", func() { w.Truncate(n) })
	returns(t, "Emit after Truncate", func() {
		for i := range events {
			text := fmt.Sprintf("kept %d", i)
			w.Emit(userEv(text))
			want = append(want, userMsg(text))
		}
	})

	closed := make(chan error, 1)
	go func() { closed <- w.Close() }()
	for !isClosed(w) {
		runtime.Gosched()
	}
	returns(t, "a call after Close", func() {
		w.Emit(userEv("late"))
		w.Truncate(0)
		if got := w.Len(); got != -1 {
			t.Errorf("Len = %d, want -1", got)
		}
		if err := w.EmitSynced(allowT2); err == nil {
			t.Error("EmitSynced = nil, want an error")
		}
	})
	select {
	case err := <-closed:
		t.Errorf("Close returned before the queue was written, err %v", err)
	default:
	}

	release()
	if err := <-closed; err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := w.Err(); err != nil {
		t.Errorf("Err = %v, want nil", err)
	}
	assertHistory(t, loadHistory(t, path), want)
}

func isClosed(w *Writer) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func TestWriter_EmitAgainstClose(t *testing.T) {
	const senders = 4
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.Emit(start("s"))

	var wg sync.WaitGroup
	running := make(chan struct{}, senders)
	for s := range senders {
		wg.Go(func() {
			for i := 0; !isClosed(w); i++ {
				w.Emit(userEv(fmt.Sprintf("%d:%d", s, i)))
				if i == 10 {
					running <- struct{}{}
				}
				if i%10 == 0 {
					w.Len()
					_ = w.EmitSynced(Warning{Message: "synced"})
				}
			}
		})
	}
	for range senders {
		<-running
	}
	for range 2 {
		wg.Go(func() {
			if err := w.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		})
	}
	wg.Wait()

	next := map[string]int{}
	for _, m := range loadHistory(t, path) {
		sender, i, _ := strings.Cut(m.Content[0].Text, ":")
		if want := fmt.Sprint(next[sender]); i != want {
			t.Fatalf("sender %s: message %s, want %s", sender, i, want)
		}
		next[sender]++
	}
	if len(next) != senders {
		t.Errorf("messages of %d senders, want %d", len(next), senders)
	}
}

func TestWriter_CallerMayChangeAnEventAfterEmit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.Emit(start("s"))
	s, release := stall(t, w)
	w.Emit(userEv("first"))
	<-s.writing
	ev := userEv("as sent")
	w.Emit(ev)
	ev.Content[0].Text = "changed"
	release()
	closeWriter(t, w)
	assertHistory(t, loadHistory(t, path), []common.Message{userMsg("first"), userMsg("as sent")})
}

func TestWriter_WrittenLinesAreReleased(t *testing.T) {
	w := openTestWriter(t, filepath.Join(t.TempDir(), "s.jsonl"))
	s, release := stall(t, w)
	w.Emit(userEv("first"))
	<-s.writing
	written := func() weak.Pointer[byte] {
		line := []byte(encodedLine(t, userEv("written")))
		w.send(lineReq{line: line})
		return weak.Make(&line[0])
	}()
	w.Emit(userEv("last"))
	for range 2 {
		s.allow <- struct{}{}
		<-s.writing
	}

	runtime.GC()
	if written.Value() != nil {
		t.Error("the queue still holds a written line")
	}
	release()
}
