package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestWriter(t *testing.T) {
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

func TestWriterWriteFailure(t *testing.T) {
	w, err := OpenWriter(filepath.Join(t.TempDir(), "test.jsonl"))
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	if w.Err() != nil {
		t.Fatalf("Err before failure = %v, want nil", w.Err())
	}
	fw := &failWriter{}
	w.out = fw
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "a"}}})
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "b"}}})
	if err := w.Close(); err == nil || err.Error() != "disk full" {
		t.Errorf("Close = %v, want the write error", err)
	}
	if first, second := w.TakeErr(), w.TakeErr(); first == nil || second != nil {
		t.Errorf("TakeErr = %v, then %v; want the error once", first, second)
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

func textMessage(text string) UserMessage {
	return UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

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
	w.Truncate(0)
}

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
	w.Len()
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

type shortWriter struct {
	f    *os.File
	cuts []int
}

func (s *shortWriter) Write(p []byte) (int, error) {
	if len(s.cuts) == 0 {
		return s.f.Write(p)
	}
	n := s.cuts[0]
	if n < 0 {
		n += len(p)
	}
	s.cuts = s.cuts[1:]
	n, err := s.f.Write(p[:n])
	return n, errors.Join(errors.New("disk full"), err)
}

func encodedLine(t *testing.T, ev any) string {
	t.Helper()
	raw, err := EncodeEvent(ev)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw) + "\n"
}

func openTestWriter(t *testing.T, path string) *Writer {
	t.Helper()
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func closeWriter(t *testing.T, w *Writer) {
	t.Helper()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func closeFailedWriter(t *testing.T, w *Writer) {
	t.Helper()
	if err := w.Close(); err == nil {
		t.Error("Close = nil, want the first write error")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func loadHistory(t *testing.T, path string) []common.Message {
	t.Helper()
	sess, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return sess.History
}

func TestOpenWriter_AfterCutOffLine(t *testing.T) {
	head := encodedLine(t, start("s")) + encodedLine(t, userEv("first"))
	reply := encodedLine(t, asstEv("reply"))
	for _, c := range []struct {
		name string
		tail string
		want []common.Message
	}{
		{"half a line", reply[:len(reply)/2], []common.Message{userMsg("first"), userMsg("SECOND"), asstMsg("answer")}},
		{"only the newline is missing", strings.TrimSuffix(reply, "\n"),
			[]common.Message{userMsg("first"), asstMsg("reply"), userMsg("SECOND"), asstMsg("answer")}},
		{"a whole line", reply, []common.Message{userMsg("first"), asstMsg("reply"), userMsg("SECOND"), asstMsg("answer")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := writeLines(t, head+c.tail)
			w := openTestWriter(t, path)
			w.Emit(userEv("SECOND"))
			w.Emit(asstEv("answer"))
			closeWriter(t, w)
			assertHistory(t, loadHistory(t, path), c.want)
			if got := readFile(t, path); strings.Contains(got, "\n\n") {
				t.Errorf("file has an empty line: %q", got)
			}
		})
	}
}

func TestWriter_AfterShortWrite(t *testing.T) {
	for _, c := range []struct {
		name string
		cuts []int
		want []common.Message
	}{
		{"half a line", []int{20}, []common.Message{userMsg("b"), userMsg("c")}},
		{"only the newline is missing", []int{-1}, []common.Message{userMsg("b"), userMsg("c")}},
		{"nothing written", []int{0}, []common.Message{userMsg("b"), userMsg("c")}},
		{"then nothing written", []int{20, 0}, []common.Message{userMsg("c")}},
		{"then only the new newline", []int{20, 1}, []common.Message{userMsg("c")}},
		{"twice", []int{20, 20}, []common.Message{userMsg("c")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "s.jsonl")
			w := openTestWriter(t, path)
			w.Emit(start("s"))
			w.Len()
			w.out = &shortWriter{f: w.f, cuts: c.cuts}
			for _, s := range []string{"a", "b", "c"} {
				w.Emit(userEv(s))
			}
			closeFailedWriter(t, w)
			assertHistory(t, loadHistory(t, path), c.want)
			if got := readFile(t, path); strings.Contains(got, "\n\n") {
				t.Errorf("file has an empty line: %q", got)
			}
		})
	}
}

func TestWriter_TruncateAroundCutOffLine(t *testing.T) {
	head := encodedLine(t, start("s")) + encodedLine(t, userEv("first"))
	reply := encodedLine(t, asstEv("reply"))

	t.Run("back to the cut-off line", func(t *testing.T) {
		before := head + reply[:len(reply)/2]
		path := writeLines(t, before)
		w := openTestWriter(t, path)
		n := w.Len()
		if n != int64(len(before)) {
			t.Fatalf("Len = %d, want %d", n, len(before))
		}
		w.Emit(userEv("removed"))
		w.Truncate(n)
		w.Len()
		if got := readFile(t, path); got != before {
			t.Fatalf("file after Truncate = %q, want %q", got, before)
		}
		w.Emit(userEv("next"))
		closeWriter(t, w)
		assertHistory(t, loadHistory(t, path), []common.Message{userMsg("first"), userMsg("next")})
	})

	t.Run("back to a mark after the new newline", func(t *testing.T) {
		path := writeLines(t, head+reply[:len(reply)/2])
		w := openTestWriter(t, path)
		w.Emit(userEv("second"))
		n := w.Len()
		if size := int64(len(readFile(t, path))); n != size {
			t.Fatalf("Len = %d, want the file size %d", n, size)
		}
		w.Emit(userEv("removed"))
		w.Truncate(n)
		w.Emit(userEv("next"))
		closeWriter(t, w)
		assertHistory(t, loadHistory(t, path), []common.Message{userMsg("first"), userMsg("second"), userMsg("next")})
	})

	t.Run("cuts a short write away", func(t *testing.T) {
		path := writeLines(t, head)
		w := openTestWriter(t, path)
		n := w.Len()
		w.out = &shortWriter{f: w.f, cuts: []int{20}}
		w.Emit(userEv("removed"))
		w.Truncate(n)
		w.Emit(userEv("next"))
		closeFailedWriter(t, w)
		if got := readFile(t, path); !strings.HasPrefix(got, head+"{") {
			t.Errorf("file = %q, want the next line straight after %q", got, head)
		}
		assertHistory(t, loadHistory(t, path), []common.Message{userMsg("first"), userMsg("next")})
	})
}

func TestOpenWriter_NewFileStaysBlank(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	if n := w.Len(); n != 0 {
		t.Errorf("Len of a new file = %d, want 0", n)
	}
	w.Emit(start("s"))
	w.Emit(SessionEnd{Reason: "done"})
	closeWriter(t, w)
	if got := readFile(t, path); !strings.HasPrefix(got, "{") {
		t.Errorf("file starts with %q, want a JSON line", got[:1])
	}
	if blank, err := isBlank(path, false); err != nil || !blank {
		t.Errorf("isBlank = %v, %v; want true", blank, err)
	}
}

func parkedFile(t *testing.T) string {
	t.Helper()
	var lines strings.Builder
	for _, ev := range parkedEvents(SessionEnd{Reason: "parked"}) {
		lines.WriteString(encodedLine(t, ev))
	}
	return lines.String()
}

func isParked(t *testing.T, path string) bool {
	t.Helper()
	sess, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return sess.Parked != nil
}

var allowT2 = Approval{ToolUseID: "t2", Outcome: "user_once"}

func TestWriter_EmitSynced(t *testing.T) {
	path := writeLines(t, parkedFile(t))
	w := openTestWriter(t, path)
	var atSync string
	w.sync = func() error {
		atSync = readFile(t, path)
		return w.f.Sync()
	}
	if err := w.EmitSynced(allowT2); err != nil {
		t.Fatalf("EmitSynced: %v", err)
	}
	if !strings.Contains(atSync, `"type":"approval"`) {
		t.Errorf("file at the sync = %q, want the approval in it", atSync)
	}
	if isParked(t, path) {
		t.Error("the call is still parked")
	}
}

func TestWriter_EmitSyncedReturnsItsOwnError(t *testing.T) {
	path := writeLines(t, parkedFile(t))
	w := openTestWriter(t, path)
	w.out = &shortWriter{f: w.f, cuts: []int{20}}
	w.Emit(Warning{Message: "lost"})
	if err := w.EmitSynced(allowT2); err != nil {
		t.Errorf("EmitSynced = %v, want nil after the failure of an earlier line", err)
	}
	if w.Err() == nil {
		t.Error("Err = nil, want the error of the earlier line")
	}
	closeFailedWriter(t, w)
	if err := w.EmitSynced(allowT2); err == nil {
		t.Error("EmitSynced after Close = nil, want an error")
	}
}

func TestWriter_FailedEmitSyncedLeavesNoTrace(t *testing.T) {
	short := func(n int) func(*Writer) {
		return func(w *Writer) { w.out = &shortWriter{f: w.f, cuts: []int{n}} }
	}
	badSync := func(w *Writer) {
		w.sync = func() error {
			w.sync = w.f.Sync
			return errors.New("disk full")
		}
	}
	head := parkedFile(t)
	for _, c := range []struct {
		name   string
		before string
		fail   func(*Writer)
		parked bool
	}{
		{"half a line", head, short(20), true},
		{"only the newline is missing", head, short(-1), true},
		{"nothing written", head, short(0), true},
		{"sync fails", head, badSync, true},
		{"after a cut-off line", head + `{"type":"warn`, short(20), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := writeLines(t, c.before)
			w := openTestWriter(t, path)
			c.fail(w)
			if err := w.EmitSynced(allowT2); err == nil || !strings.Contains(err.Error(), "disk full") {
				t.Errorf("EmitSynced = %v, want disk full", err)
			}
			if got := readFile(t, path); got != c.before {
				t.Errorf("file = %q, want it as before", got)
			}
			if got := isParked(t, path); got != c.parked {
				t.Errorf("parked = %v, want %v", got, c.parked)
			}
			n := w.Len()
			w.Emit(userEv("removed"))
			w.Truncate(n)
			w.Emit(userEv("next"))
			closeFailedWriter(t, w)
			got := readFile(t, path)
			if strings.Contains(got, "removed") || strings.Contains(got, "\n\n") {
				t.Errorf("file = %q", got)
			}
			if hist := loadHistory(t, path); !reflect.DeepEqual(hist[len(hist)-1], userMsg("next")) {
				t.Errorf("last message = %+v, want next", hist[len(hist)-1])
			}
		})
	}
}

func TestWriter_CannotCutBackClearsThePark(t *testing.T) {
	path := writeLines(t, parkedFile(t))
	w := openTestWriter(t, path)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		_ = f.Close()
		t.Skip("this user can write to a read-only file")
	}
	w.out = &shortWriter{f: w.f, cuts: []int{20}}
	if err := w.EmitSynced(allowT2); err == nil {
		t.Error("EmitSynced = nil, want an error")
	}
	if isParked(t, path) {
		t.Error("still parked after half an approval")
	}
	w.Emit(userEv("next"))
	closeFailedWriter(t, w)
	if hist := loadHistory(t, path); !reflect.DeepEqual(hist[len(hist)-1], userMsg("next")) {
		t.Errorf("last message = %+v, want next", hist[len(hist)-1])
	}
}

func TestWriter_FailedSyncKeepsOtherLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.sync = func() error { return errors.New("not supported") }
	w.Emit(start("s"))
	w.Emit(userEv("a"))
	closeFailedWriter(t, w)
	assertHistory(t, loadHistory(t, path), []common.Message{userMsg("a")})
}

func appendForeign(t *testing.T, path string) (line string) {
	t.Helper()
	line = encodedLine(t, userEv("theirs"))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return line
}

func TestWriter_TruncateReportsForeignWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.Emit(start("s"))
	n := w.Len()
	w.Emit(userEv("mine"))
	if err := w.EmitSynced(Warning{Message: "synced"}); err != nil {
		t.Fatal(err)
	}
	appendForeign(t, path)
	before := readFile(t, path)

	w.Truncate(n)
	w.Emit(userEv("next"))
	closeFailedWriter(t, w)

	if err := w.Err(); !errors.Is(err, errForeignWrite) || !strings.Contains(err.Error(), "still in the file") {
		t.Errorf("Err = %v, want the foreign write and what it means", err)
	}
	if got := readFile(t, path); !strings.HasPrefix(got, before) {
		t.Errorf("file = %q, want it to start with %q", got, before)
	}
	assertHistory(t, loadHistory(t, path), []common.Message{userMsg("mine"), userMsg("theirs"), userMsg("next")})
}

type foreignOut struct {
	f     *os.File
	write func()
}

func (o *foreignOut) Write(p []byte) (int, error) {
	n, err := o.f.Write(p[:20])
	o.write()
	return n, errors.Join(errors.New("disk full"), err)
}

func TestWriter_FailedWriteReportsForeignWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w := openTestWriter(t, path)
	w.Emit(start("s"))
	w.Len()
	var theirs string
	w.out = &foreignOut{f: w.f, write: func() { theirs = appendForeign(t, path) }}

	err := w.EmitSynced(allowT2)
	for _, got := range []error{err, w.Err()} {
		if !errors.Is(got, errForeignWrite) || !strings.HasPrefix(got.Error(), "disk full") {
			t.Errorf("error = %v, want disk full first, then the foreign write", got)
		}
	}
	if got := readFile(t, path); !strings.HasSuffix(got, theirs) {
		t.Errorf("file = %q, want the other line kept", got)
	}
}

func TestWriter_UnreadableSizeIsNotAForeignWrite(t *testing.T) {
	for _, c := range []struct {
		name string
		call func(*Writer)
	}{
		{"Truncate", func(w *Writer) { w.Truncate(0) }},
		{"Len", func(w *Writer) {
			if n := w.Len(); n != -1 {
				t.Errorf("Len = %d, want -1", n)
			}
		}},
		{"Truncate after Len", func(w *Writer) {
			w.Len()
			w.Truncate(0)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "s.jsonl")
			w := openTestWriter(t, path)
			w.Emit(start("s"))
			w.Len()
			before := readFile(t, path)
			if err := w.f.Close(); err != nil {
				t.Fatal(err)
			}
			c.call(w)
			_ = w.Close()
			if err := w.Err(); err == nil || errors.Is(err, errForeignWrite) {
				t.Errorf("Err = %v, want the error of reading the size", err)
			}
			if got := readFile(t, path); got != before {
				t.Errorf("file = %q, want it unchanged", got)
			}
		})
	}
}
