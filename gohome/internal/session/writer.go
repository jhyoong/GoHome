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

var errForeignWrite = errors.New("another process changed the session file")

type Writer struct {
	f         *os.File
	out       io.Writer
	sync      func() error
	done      chan struct{}
	known     int64
	midLine   bool
	closeOnce sync.Once

	mu     sync.Mutex
	wake   *sync.Cond
	queue  []any
	closed bool

	errMu    sync.Mutex
	err      error
	errTaken bool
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
	if w.known, err = w.size(); err != nil {
		_ = f.Close()
		return nil, err
	}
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
	line, err := encodeLine(ev)
	if err != nil {
		w.setErr(err)
		return
	}
	if !w.send(lineReq{line: line, sync: isCritical(ev)}) {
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

type lineReq struct {
	line   []byte
	sync   bool
	synced chan error
}

func encodeLine(ev any) ([]byte, error) {
	line, err := EncodeEvent(ev)
	if err != nil {
		return nil, err
	}
	return append(line, '\n'), nil
}

func (w *Writer) EmitSynced(ev any) error {
	line, err := encodeLine(ev)
	if err != nil {
		w.setErr(err)
		return err
	}
	reply := make(chan error, 1)
	if !w.send(lineReq{line: line, sync: true, synced: reply}) {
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

func (w *Writer) size() (int64, error) {
	st, err := w.f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func (w *Writer) Err() error {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	return w.err
}

func (w *Writer) TakeErr() error {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	if w.errTaken {
		return nil
	}
	w.errTaken = w.err != nil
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
		w.setErr(w.f.Close())
	})
	return w.Err()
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
		for i, req := range batch {
			batch[i] = nil
			w.handle(req)
		}
	}
}

func (w *Writer) handle(req any) {
	switch req := req.(type) {
	case lenReq:
		size, err := w.size()
		if err != nil {
			w.setErr(err)
			req.reply <- -1
			return
		}
		w.known = size
		req.reply <- size
	case truncateReq:
		if err := w.cutTo(req.n); err != nil {
			w.setErr(fmt.Errorf("the cancelled message is still in the file and comes back when the session is resumed: %w", err))
		}
	case lineReq:
		err := w.write(req)
		w.setErr(err)
		if req.synced != nil {
			req.synced <- err
		}
	}
}

func (w *Writer) cutTo(n int64) error {
	size, err := w.size()
	if err != nil {
		return err
	}
	if size != w.known {
		slog.Warn("session: not truncating a file another process changed", "path", w.f.Name(), "size", size, "known", w.known)
		return errForeignWrite
	}
	// Windows cannot truncate O_APPEND handles.
	if err := os.Truncate(w.f.Name(), n); err != nil {
		return err
	}
	w.known = n
	w.midLine = endsMidLine(w.f)
	return nil
}

func (w *Writer) write(req lineReq) error {
	line := req.line
	if w.midLine {
		line = append([]byte{'\n'}, line...)
	}
	n, err := w.out.Write(line)
	w.known += int64(n)
	if n > 0 {
		w.midLine = line[n-1] != '\n'
	}
	failed := err != nil
	if !failed && req.sync {
		err = w.sync()
		failed = err != nil && req.synced != nil
	}
	if failed && n > 0 {
		if cutErr := w.cutTo(w.known - int64(n)); cutErr != nil {
			err = fmt.Errorf("%w; the failed line is still in the file: %w", err, cutErr)
		}
	}
	return err
}
