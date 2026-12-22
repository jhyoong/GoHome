package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestWriter(t *testing.T) {
	// A nested folder that does not exist yet: OpenWriter creates it.
	path := filepath.Join(t.TempDir(), "nested", "deep", "test.jsonl")

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}

	w.Emit(SessionStart{ID: "s1", CWD: "/tmp", Model: "m", ModelConfig: "e"})
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "hello"}}})
	w.Emit(SessionEnd{Reason: "done"})

	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// A second Close must not panic and must return nil.
	if err := w.Close(); err != nil {
		t.Errorf("second Close: got %v, want nil", err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open file: %v", err)
	}
	defer func() { _ = f.Close() }()

	wantTypes := []string{"session_start", "user_message", "session_end"}
	scanner := bufio.NewScanner(f)
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scanner: %v", err)
	}

	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}

	for i, line := range lines {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Errorf("line %d: json.Unmarshal: %v\nraw: %s", i, err, line)
			continue
		}
		var gotType string
		if err := json.Unmarshal(m["type"], &gotType); err != nil {
			t.Errorf("line %d: type unmarshal: %v", i, err)
			continue
		}
		if gotType != wantTypes[i] {
			t.Errorf("line %d: type = %q, want %q", i, gotType, wantTypes[i])
		}
	}
}

func TestOpenWriter_OwnerOnlyPerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits not meaningful on Windows")
	}
	dir := filepath.Join(t.TempDir(), "sessions", "proj")
	path := filepath.Join(dir, "s.jsonl")
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	defer func() { _ = w.Close() }()
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}
	st, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
}

// failWriter fails every write and records what it was given.
type failWriter struct {
	mu    sync.Mutex
	calls [][]byte
}

func (f *failWriter) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]byte(nil), p...))
	return 0, errors.New("disk full")
}

// A failing disk is reported by Err, and each event is written in one call
// that includes the newline, so a failed line write is not followed by a
// lone newline.
func TestWriterWriteFailure(t *testing.T) {
	w, err := OpenWriter(filepath.Join(t.TempDir(), "test.jsonl"))
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	if w.Err() != nil {
		t.Fatalf("Err before failure = %v, want nil", w.Err())
	}
	// Set before the first Emit, so the write goroutine sees it.
	fw := &failWriter{}
	w.out = fw
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "a"}}})
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "b"}}})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if w.Err() == nil {
		t.Error("Err() = nil after failed write, want error")
	}
	if len(fw.calls) != 2 {
		t.Fatalf("write calls = %d, want 2 (one per event): %q", len(fw.calls), fw.calls)
	}
	for i, c := range fw.calls {
		if len(c) < 2 || c[0] != '{' || c[len(c)-1] != '\n' {
			t.Errorf("call %d = %q, want a full JSON line ending in newline", i, c)
		}
	}
}

// A dropped late event does not panic and is logged at Warn level, so it is
// visible without debug logging.
func TestWriterEmitAfterCloseWarns(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	w, err := OpenWriter(filepath.Join(t.TempDir(), "test.jsonl"))
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	w.Emit(SessionEnd{Reason: "late"})
	if out := buf.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "after close") {
		t.Errorf("log = %q, want a WARN about the dropped event", out)
	}
}

// textMessage is a user message holding text.
func textMessage(text string) UserMessage {
	return UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

// Len and Truncate stay in order with the writes around them: Len counts
// every earlier event, Truncate removes only what came after the length, and
// a later event is appended at the new end.
func TestWriterLenAndTruncate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	w.Emit(SessionStart{ID: "s1", CWD: "/tmp", Model: "m", ModelConfig: "e", StartedAt: time.Now()})
	w.Emit(textMessage("a"))
	n := w.Len()
	if n <= 0 {
		t.Fatalf("Len = %d, want the size of the lines written so far", n)
	}
	w.Emit(textMessage("b"))
	w.Emit(AssistantMessage{Content: []common.Block{{Kind: common.BlockText, Text: "c"}}})
	w.Truncate(n)
	w.Emit(textMessage("d"))
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := w.Err(); err != nil {
		t.Errorf("Err = %v, want nil", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var got []string
	for _, m := range loaded.History {
		got = append(got, m.Content[0].Text)
	}
	if strings.Join(got, ",") != "a,d" {
		t.Errorf("messages in file = %v, want [a d]", got)
	}
}

func TestWriterLenAfterClose(t *testing.T) {
	w, err := OpenWriter(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if n := w.Len(); n != -1 {
		t.Errorf("Len after Close = %d, want -1", n)
	}
	w.Truncate(0) // must not panic
}

// Two gohome processes can have the same session open. Truncate must not
// delete lines the other one wrote.
func TestWriterTruncateKeepsOtherWritersLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	open := func() *Writer {
		w, err := OpenWriter(path)
		if err != nil {
			t.Fatalf("OpenWriter: %v", err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	w, other := open(), open()
	n := w.Len()
	w.Emit(textMessage("mine"))
	w.Len() // written before the other line
	other.Emit(textMessage("theirs"))
	other.Len()

	w.Truncate(n)
	w.Len()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "theirs") {
		t.Errorf("file = %q, want the other writer's line kept", raw)
	}
}
