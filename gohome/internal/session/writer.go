package session

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Writer asynchronously writes JSONL events to a file.
type Writer struct {
	f         *os.File
	out       io.Writer // f, replaced in tests to simulate write failures
	ch        chan any
	done      chan struct{}
	known     int64 // file size at the last Len plus what w wrote since; used only by run
	closeOnce sync.Once
	closeErr  error

	// mu guards closed: Emit holds the read lock while sending so Close
	// cannot close ch underneath it.
	mu     sync.RWMutex
	closed bool

	// errMu guards err, the first write, encode or sync error.
	errMu sync.Mutex
	err   error
}

// OpenWriter opens (or creates) the JSONL file at path, creating parent directories
// as needed, and starts the background write goroutine.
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

// Emit sends ev to the background writer. It does not block unless the
// channel buffer (64) is full. Events emitted after Close are dropped.
func (w *Writer) Emit(ev any) {
	if !w.send(ev) {
		slog.Warn("session: dropping event emitted after close", "type", fmt.Sprintf("%T", ev))
	}
}

// send puts v on the write queue. It returns false after Close.
func (w *Writer) send(v any) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return false
	}
	w.ch <- v
	return true
}

// lenReq asks the background writer for the file size.
type lenReq struct{ reply chan int64 }

// truncateReq asks the background writer to cut the file to n bytes.
type truncateReq struct{ n int64 }

// Len waits until every event emitted before it is written and returns the
// file size. It returns -1 after Close or when the size cannot be read.
func (w *Writer) Len() int64 {
	reply := make(chan int64, 1)
	if !w.send(lenReq{reply}) {
		return -1
	}
	return <-reply
}

// Truncate cuts the file to n bytes after every event emitted before it is
// written. n must come from Len. Later events are appended at the new end. An
// error is reported by Err. The file is left as it is when another process
// wrote to it since Len, so its lines are not lost. A call after Close is
// dropped.
func (w *Writer) Truncate(n int64) {
	if !w.send(truncateReq{n}) {
		slog.Warn("session: dropping truncate requested after close")
	}
}

// size returns the file size, or -1 when it cannot be read.
func (w *Writer) size() int64 {
	st, err := w.f.Stat()
	if err != nil {
		return -1
	}
	return st.Size()
}

// Err returns the first write, encode or sync error seen by the background
// writer, or nil if none has occurred.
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

// Close flushes all queued events and closes the file.
// It is idempotent: the second and subsequent calls are no-ops that return nil.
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

// isCritical reports whether ev requires an fsync after writing.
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
			// By path: on Windows a file opened with O_APPEND has no right
			// to be truncated through its own handle.
			w.setErr(os.Truncate(w.f.Name(), req.n))
			continue
		}
		line, err := EncodeEvent(ev)
		if err != nil {
			// Skip unencodable events rather than crashing the goroutine.
			w.setErr(err)
			continue
		}
		// One write per line, so a failed write is not followed by a lone
		// newline.
		n, err := w.out.Write(append(line, '\n'))
		w.known += int64(n)
		w.setErr(err)
		if isCritical(ev) {
			w.setErr(w.f.Sync())
		}
	}
}
