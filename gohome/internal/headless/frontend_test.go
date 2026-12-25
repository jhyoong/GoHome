package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
)

var _ agent.Frontend = (*Frontend)(nil)

func TestAwaitUserInput_OneShotHasNoInput(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(false, &buf, Options{Policy: PolicyYolo})

	if _, err := fe.AwaitUserInput(context.Background()); !errors.Is(err, ErrExit) {
		t.Errorf("err = %v, want ErrExit", err)
	}
}

func TestEmit_PlainText_AccumulatesTokenDeltas(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(false, &buf, Options{Policy: PolicyYolo})

	fe.Emit("s1", agent.Event{Kind: agent.EventSending})
	fe.Emit("s1", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Hello"})
	fe.Emit("s1", agent.Event{Kind: agent.EventTokenDelta, TextDelta: " world"})
	fe.Emit("s1", agent.Event{Kind: agent.EventTurnDone})

	got := fe.FinalText()
	if got != "Hello world" {
		t.Errorf("FinalText() = %q, want %q", got, "Hello world")
	}

	if buf.Len() != 0 {
		t.Errorf("expected no output to writer in plain mode, got %q", buf.String())
	}
}

func TestEmit_Verbose_WritesJSONLines(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(true, &buf, Options{Policy: PolicyYolo})

	fe.Emit("s1", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "hi"})
	fe.Emit("s1", agent.Event{Kind: agent.EventTurnDone, StopReason: "end_turn"})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), buf.String())
	}

	var ev1 map[string]interface{}
	if err := json.Unmarshal([]byte(lines[0]), &ev1); err != nil {
		t.Fatalf("line 1 not valid JSON: %v", err)
	}
	if ev1["kind"] != "token_delta" {
		t.Errorf("line 1 kind = %v, want token_delta", ev1["kind"])
	}
}

func TestRequestApproval_ReturnsAllowOnce(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(false, &buf, Options{Policy: PolicyYolo})

	dec, err := fe.RequestApproval(context.Background(), guard.ApprovalRequest{
		Tool:    "shell",
		Summary: "rm -rf /",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Outcome != guard.AllowOnce {
		t.Errorf("outcome = %v, want AllowOnce", dec.Outcome)
	}
}

func TestAwaitUserInput_Interactive(t *testing.T) {
	tests := []struct {
		name        string
		input       io.Reader
		texts       []string
		wantErr     func(error) bool
		errDesc     string
		wantOutputs []string
	}{
		{name: "reads user message", input: strings.NewReader("{\"type\":\"user_message\",\"content\":\"hello world\"}\n"),
			texts: []string{"hello world"}},
		{name: "multi turn", input: strings.NewReader(
			"{\"type\":\"user_message\",\"content\":\"first\"}\n" +
				"{\"type\":\"user_message\",\"content\":\"second\"}\n"),
			texts: []string{"first", "second"}},
		{name: "skips malformed json", input: strings.NewReader("not json\n{\"type\":\"user_message\",\"content\":\"valid\"}\n"),
			texts: []string{"valid"}, wantOutputs: []string{"warning"}},
		{name: "unknown type warning", input: strings.NewReader("{\"type\":\"foo\"}\n{\"type\":\"user_message\",\"content\":\"ok\"}\n"),
			texts: []string{"ok"}, wantOutputs: []string{"unknown input type"}},
		{name: "exit message", input: strings.NewReader("{\"type\":\"exit\"}\n"),
			wantErr: func(err error) bool { return errors.Is(err, ErrExit) }, errDesc: "ErrExit"},
		{name: "eof", input: strings.NewReader(""),
			wantErr: func(err error) bool { return errors.Is(err, ErrExit) }, errDesc: "ErrExit"},
		{name: "reader error", input: errReader{},
			wantErr: func(err error) bool {
				return err != nil && !errors.Is(err, ErrExit) && strings.Contains(err.Error(), "reading stdin")
			}, errDesc: "an IO error containing 'reading stdin', not ErrExit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			fe := NewInteractiveFrontend(tt.input, &buf, Options{Policy: PolicyYolo})
			for i, want := range tt.texts {
				got, err := fe.AwaitUserInput(context.Background())
				if err != nil {
					t.Fatalf("turn %d: unexpected error: %v", i+1, err)
				}
				if got.Text != want {
					t.Errorf("turn %d: got %q, want %q", i+1, got.Text, want)
				}
			}
			if tt.wantErr != nil {
				if _, err := fe.AwaitUserInput(context.Background()); !tt.wantErr(err) {
					t.Errorf("err = %v, want %s", err, tt.errDesc)
				}
			}
			for _, sub := range tt.wantOutputs {
				if !strings.Contains(buf.String(), sub) {
					t.Errorf("expected %q in output, got %q", sub, buf.String())
				}
			}
		})
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestEmit_PlainText_OnlyFinalMainReply(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(false, &buf, Options{Policy: PolicyYolo})
	fe.SetMainSession("main")

	fe.Emit("main", agent.Event{Kind: agent.EventSending})
	fe.Emit("main", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "let me check"})
	fe.Emit("child", agent.Event{Kind: agent.EventSending})
	fe.Emit("child", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "child text"})
	fe.Emit("main", agent.Event{Kind: agent.EventSending})
	fe.Emit("main", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "final"})
	fe.Emit("child", agent.Event{Kind: agent.EventTokenDelta, TextDelta: " more child"})

	if got := fe.FinalText(); got != "final" {
		t.Errorf("FinalText() = %q, want %q", got, "final")
	}
}

func TestAwaitUserInput_Interactive_CtxCancelWhileBlocked(t *testing.T) {
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	fe := NewInteractiveFrontend(pr, io.Discard, Options{Policy: PolicyYolo})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := fe.AwaitUserInput(ctx)
		done <- err
	}()
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AwaitUserInput did not return after ctx cancel")
	}
}

func TestAwaitUserInput_Interactive_LongLine(t *testing.T) {
	content := strings.Repeat("x", 70*1024)
	line, _ := json.Marshal(map[string]string{"type": "user_message", "content": content})
	fe := NewInteractiveFrontend(strings.NewReader(string(line)+"\n"), io.Discard, Options{Policy: PolicyYolo})

	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Text != content {
		t.Errorf("got %d bytes, want %d", len(got.Text), len(content))
	}
}

func (f *Frontend) ExitRequested() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exitRequested
}

func TestJSONL_ImagesField(t *testing.T) {
	img := writeTestPNG(t, t.TempDir())

	in := `{"type":"user_message","content":"hi","images":["` + filepath.ToSlash(img) + `"]}` + "\n"
	fe := NewInteractiveFrontend(strings.NewReader(in), &bytes.Buffer{}, Options{})
	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "hi" || len(got.Images) != 1 || got.Images[0].Source() != img {
		t.Errorf("got %+v, want text hi and images [%s]", got, img)
	}
}

func TestJSONL_ImageWithBlankText(t *testing.T) {
	img := writeTestPNG(t, t.TempDir())

	in := `{"type":"user_message","content":" \n","images":["` + filepath.ToSlash(img) + `"]}` + "\n"
	fe := NewInteractiveFrontend(strings.NewReader(in), &bytes.Buffer{}, Options{})
	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Images) != 1 {
		t.Errorf("got %+v, want one image", got)
	}
}

func TestJSONL_BadImageSkipsMessage(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := `{"type":"user_message","content":"first","images":["` + filepath.ToSlash(bad) + `"]}` + "\n" +
		`{"type":"user_message","content":"second"}` + "\n"
	var out bytes.Buffer
	fe := NewInteractiveFrontend(strings.NewReader(in), &out, Options{})
	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "second" {
		t.Errorf("got %q, want the next valid message", got.Text)
	}
	if !strings.Contains(out.String(), "user_message skipped: image") || !strings.Contains(out.String(), "notes.txt") {
		t.Errorf("output = %q, want a warning naming the image", out.String())
	}
}

func TestJSONL_CorruptImageBodySkipsMessage(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.png")
	if err := os.WriteFile(bad, imagetest.HugePNG(4, 4), 0o600); err != nil {
		t.Fatal(err)
	}
	in := `{"type":"user_message","content":"first","images":["` + filepath.ToSlash(bad) + `"]}` + "\n" +
		`{"type":"user_message","content":"second"}` + "\n"
	var out bytes.Buffer
	fe := NewInteractiveFrontend(strings.NewReader(in), &out, Options{})
	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "second" {
		t.Errorf("got %q, want the next valid message", got.Text)
	}
	if !strings.Contains(out.String(), "user_message skipped: image") || !strings.Contains(out.String(), "bad.png") {
		t.Errorf("output = %q, want a warning naming the image", out.String())
	}
}

func writeTestPNG(t *testing.T, dir string) string {
	t.Helper()
	img := filepath.Join(dir, "a.png")
	imagetest.WritePNG(t, img, 2, 2)
	return img
}

func TestEmit_SetsSessionID(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend(true, &buf, Options{Policy: PolicyYolo})
	fe.Emit("s1", agent.Event{Kind: agent.EventNotice, Notice: "hi"})
	if !strings.Contains(buf.String(), `"sessionID":"s1"`) {
		t.Errorf("output %q has no session ID s1", buf.String())
	}
}

func TestJSONL_EmptyMessageSkipped(t *testing.T) {
	for _, line := range []string{
		`{"type":"user_message"}`,
		`{"type":"user_message","content":" \n"}`,
		`{"type":"user_message","contents":"hi"}`,
	} {
		var out bytes.Buffer
		fe := NewInteractiveFrontend(strings.NewReader(line+"\n"+`{"type":"user_message","content":"next"}`+"\n"), &out, Options{})
		got, err := fe.AwaitUserInput(context.Background())
		if err != nil || got.Text != "next" {
			t.Errorf("%s: got %+v, %v; want the next message", line, got, err)
		}
		if want := `"message":"user_message skipped: the message is empty"`; !strings.Contains(out.String(), want) {
			t.Errorf("%s: output = %q, want %s", line, out.String(), want)
		}
	}
}
