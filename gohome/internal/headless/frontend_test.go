package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

var _ agent.Frontend = (*Frontend)(nil)

func TestNewFrontend(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend("hello", false, &buf, Options{Policy: PolicyYolo})
	if fe == nil {
		t.Fatal("NewFrontend returned nil")
	}
}

func TestAwaitUserInput_FirstCall(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend("do something", false, &buf, Options{Policy: PolicyYolo})

	ctx := context.Background()
	text, err := fe.AwaitUserInput(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "do something" {
		t.Errorf("got %q, want %q", text, "do something")
	}
}

func TestAwaitUserInput_SecondCall_Blocks(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend("hello", false, &buf, Options{Policy: PolicyYolo})

	ctx := context.Background()
	_, _ = fe.AwaitUserInput(ctx) // consume first call

	ctx2, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, err := fe.AwaitUserInput(ctx2)
	if err != context.Canceled {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

func TestEmit_PlainText_AccumulatesTokenDeltas(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend("x", false, &buf, Options{Policy: PolicyYolo})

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
	fe := NewFrontend("x", true, &buf, Options{Policy: PolicyYolo})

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
	fe := NewFrontend("x", false, &buf, Options{Policy: PolicyYolo})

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

func TestAwaitUserInput_Interactive_ReadsUserMessage(t *testing.T) {
	input := strings.NewReader("{\"type\":\"user_message\",\"content\":\"hello world\"}\n")
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	text, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "hello world" {
		t.Errorf("got %q, want %q", text, "hello world")
	}
}

func TestAwaitUserInput_Interactive_ExitMessage(t *testing.T) {
	input := strings.NewReader("{\"type\":\"exit\"}\n")
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	_, err := fe.AwaitUserInput(context.Background())
	if !errors.Is(err, ErrExit) {
		t.Errorf("expected ErrExit, got %v", err)
	}
}

func TestAwaitUserInput_Interactive_EOF(t *testing.T) {
	input := strings.NewReader("")
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	_, err := fe.AwaitUserInput(context.Background())
	if !errors.Is(err, ErrExit) {
		t.Errorf("expected ErrExit on EOF, got %v", err)
	}
}

func TestAwaitUserInput_Interactive_SkipsMalformedJSON(t *testing.T) {
	input := strings.NewReader("not json\n{\"type\":\"user_message\",\"content\":\"valid\"}\n")
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	text, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "valid" {
		t.Errorf("got %q, want %q", text, "valid")
	}
	if !strings.Contains(buf.String(), "warning") {
		t.Errorf("expected warning in output, got %q", buf.String())
	}
}

func TestAwaitUserInput_Interactive_MultiTurn(t *testing.T) {
	input := strings.NewReader(
		"{\"type\":\"user_message\",\"content\":\"first\"}\n" +
			"{\"type\":\"user_message\",\"content\":\"second\"}\n",
	)
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	text1, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("turn 1: unexpected error: %v", err)
	}
	if text1 != "first" {
		t.Errorf("turn 1: got %q, want %q", text1, "first")
	}

	text2, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("turn 2: unexpected error: %v", err)
	}
	if text2 != "second" {
		t.Errorf("turn 2: got %q, want %q", text2, "second")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestAwaitUserInput_Interactive_ReaderError(t *testing.T) {
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(errReader{}, true, &buf, Options{Policy: PolicyYolo})

	_, err := fe.AwaitUserInput(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if errors.Is(err, ErrExit) {
		t.Error("expected IO error, not ErrExit")
	}
	if !strings.Contains(err.Error(), "reading stdin") {
		t.Errorf("expected 'reading stdin' in error, got %q", err.Error())
	}
}

func TestAwaitUserInput_Interactive_UnknownTypeWarning(t *testing.T) {
	input := strings.NewReader("{\"type\":\"foo\"}\n{\"type\":\"user_message\",\"content\":\"ok\"}\n")
	var buf bytes.Buffer
	fe := NewInteractiveFrontend(input, true, &buf, Options{Policy: PolicyYolo})

	text, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "ok" {
		t.Errorf("got %q, want %q", text, "ok")
	}
	if !strings.Contains(buf.String(), "unknown input type") {
		t.Errorf("expected unknown type warning in output, got %q", buf.String())
	}
}

func TestEmit_PlainText_OnlyFinalMainReply(t *testing.T) {
	var buf bytes.Buffer
	fe := NewFrontend("x", false, &buf, Options{Policy: PolicyYolo})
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
	fe := NewInteractiveFrontend(pr, true, io.Discard, Options{Policy: PolicyYolo})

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
	fe := NewInteractiveFrontend(strings.NewReader(string(line)+"\n"), true, io.Discard, Options{Policy: PolicyYolo})

	got, err := fe.AwaitUserInput(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != content {
		t.Errorf("got %d bytes, want %d", len(got), len(content))
	}
}
