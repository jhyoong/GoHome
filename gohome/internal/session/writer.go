package session

import (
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
	ch        chan any
	done      chan struct{}
	known     int64
	closeOnce sync.Once
	closeErr  error

	mu     sync.RWMutex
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
		f:    f,
		out:  f,
		ch:   make(chan any, 64),
		done: make(chan struct{}),
	}
	go w.run()
	return w, nil
}

func (w *Writer) Emit(ev any) {
	if !w.send(ev) {
		slog.Warn("session: dropping event emitted after close", "type", fmt.Sprintf("%T", ev))
	}
}

func (w *Writer) send(v any) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return false
	}
	w.ch <- v
	return true
}

type lenReq struct{ reply chan int64 }

type truncateReq struct{ n int64 }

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
		close(w.ch)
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
	for ev := range w.ch {
		switch req := ev.(type) {
		case lenReq:
			w.known = w.size()
			req.reply <- w.known
			continue
		case truncateReq:
			if size := w.size(); size != w.known {
				slog.Warn("session: not truncating a file another process wrote to", "path", w.f.Name(), "size", size, "known", w.known)
				continue
			}
			w.known = req.n
			// Windows cannot truncate O_APPEND handles.
			w.setErr(os.Truncate(w.f.Name(), req.n))
			continue
		}
		line, err := EncodeEvent(ev)
		if err != nil {
			w.setErr(err)
			continue
		}
		n, err := w.out.Write(append(line, '\n'))
		w.known += int64(n)
		w.setErr(err)
		if isCritical(ev) {
			w.setErr(w.f.Sync())
		}
	}
}
