package session

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

type Writer struct {
	f         *os.File
	out       io.Writer
	sync      func() error
	done      chan struct{}
	known     int64
	midLine   bool
	closeOnce sync.Once
	closeErr  error

	mu     sync.Mutex
	wake   *sync.Cond
	queue  []any
	closed bool

	errMu sync.Mutex
	err   error
}

func OpenWriter(path string) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	w := &Writer{
		f:       f,
		out:     f,
		sync:    f.Sync,
		done:    make(chan struct{}),
		midLine: endsMidLine(f),
	}
	w.wake = sync.NewCond(&w.mu)
	w.known = w.size()
	go w.run()
	return w, nil
}

func endsMidLine(w *os.File) bool {
	st, err := w.Stat()
	if err != nil {
		return true
	}
	if st.Size() == 0 {
		return false
	}
	r, err := os.Open(w.Name())
	if err != nil {
		return true
	}
	defer func() { _ = r.Close() }()
	last := make([]byte, 1)
	_, err = r.ReadAt(last, st.Size()-1)
	return err != nil || last[0] != '\n'
}

func (w *Writer) Emit(ev any) {
	if !w.send(ev) {
		slog.Warn("session: dropping event emitted after close", "type", fmt.Sprintf("%T", ev))
	}
}

func (w *Writer) send(v any) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	w.queue = append(w.queue, v)
	w.wake.Signal()
	return true
}

func (w *Writer) take() []any {
	w.mu.Lock()
	defer w.mu.Unlock()
	for len(w.queue) == 0 && !w.closed {
		w.wake.Wait()
	}
	batch := w.queue
	w.queue = nil
	return batch
}

type lenReq struct{ reply chan int64 }

type truncateReq struct{ n int64 }

type syncedReq struct {
	ev    any
	reply chan error
}

func (w *Writer) EmitSynced(ev any) error {
	reply := make(chan error, 1)
	if !w.send(syncedReq{ev, reply}) {
		return errors.New("the session file is closed")
	}
	return <-reply
}

func (w *Writer) Len() int64 {
	reply := make(chan int64, 1)
	if !w.send(lenReq{reply}) {
		return -1
	}
	return <-reply
}

func (w *Writer) Truncate(n int64) {
	if !w.send(truncateReq{n}) {
		slog.Warn("session: dropping truncate requested after close")
	}
}

func (w *Writer) size() int64 {
	st, err := w.f.Stat()
	if err != nil {
		return -1
	}
	return st.Size()
}

func (w *Writer) Err() error {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	return w.err
}

func (w *Writer) setErr(err error) {
	if err == nil {
		return
	}
	w.errMu.Lock()
	defer w.errMu.Unlock()
	if w.err == nil {
		w.err = err
	}
}

func (w *Writer) Close() error {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.wake.Signal()
		w.mu.Unlock()
		<-w.done
		w.closeErr = w.f.Close()
	})
	return w.closeErr
}

func isCritical(ev any) bool {
	switch ev.(type) {
	case SessionStart, SessionEnd, Approval:
		return true
	}
	return false
}

func (w *Writer) run() {
	defer close(w.done)
	for batch := w.take(); len(batch) > 0; batch = w.take() {
		for i, ev := range batch {
			batch[i] = nil
			w.handle(ev)
		}
	}
}

func (w *Writer) handle(ev any) {
	switch req := ev.(type) {
	case lenReq:
		w.known = w.size()
		req.reply <- w.known
	case truncateReq:
		w.cutTo(req.n)
	case syncedReq:
		err := w.write(req.ev, true)
		w.setErr(err)
		req.reply <- err
	default:
		w.setErr(w.write(ev, false))
	}
}

func (w *Writer) cutTo(n int64) {
	if size := w.size(); size != w.known {
		slog.Warn("session: not truncating a file another process wrote to", "path", w.f.Name(), "size", size, "known", w.known)
		return
	}
	// Windows cannot truncate O_APPEND handles.
	if err := os.Truncate(w.f.Name(), n); err != nil {
		w.setErr(err)
		return
	}
	w.known = n
	w.midLine = endsMidLine(w.f)
}

func (w *Writer) write(ev any, mustSync bool) error {
	line, err := EncodeEvent(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if w.midLine {
		line = append([]byte{'\n'}, line...)
	}
	n, err := w.out.Write(line)
	w.known += int64(n)
	if n > 0 {
		w.midLine = line[n-1] != '\n'
	}
	failed := err != nil
	if !failed && (mustSync || isCritical(ev)) {
		err = w.sync()
		failed = err != nil && mustSync
	}
	if failed && n > 0 {
		w.cutTo(w.known - int64(n))
	}
	return err
}
