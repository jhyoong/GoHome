package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestCheckControl(t *testing.T) {
	for _, c := range []struct {
		name string
		goos string
		set  string
		code int
		want string
	}{
		{"alone", "linux", "", 0, ""},
		{"all allowed flags", "darwin", "cwd session resume model auto yolo", 0, ""},
		{"prompt", "linux", "prompt", exitUsage, "--prompt cannot be used with --control"},
		{"approve", "linux", "approve cwd", exitUsage, "--approve"},
		{"image", "linux", "image", exitUsage, "--image"},
		{"silent", "linux", "silent", exitUsage, "--silent"},
		{"verbose", "linux", "verbose", exitUsage, "--verbose"},
		{"version", "linux", "version", exitUsage, "--version"},
		{"config", "linux", "config", exitUsage, "--config"},
		{"system prompt", "linux", "show-system-prompt", exitUsage, "--show-system-prompt"},
		{"a flag it does not know", "linux", "brand-new", exitUsage, "--brand-new"},
		{"windows", "windows", "cwd", exitError, "not supported on Windows"},
		{"windows, usage error", "windows", "prompt", exitUsage, "--prompt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, err := checkControl(c.goos, append(strings.Fields(c.set), "control"))
			if code != c.code {
				t.Errorf("code = %d, want %d", code, c.code)
			}
			if (err != nil) != (c.want != "") || err != nil && !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunOutcome(t *testing.T) {
	for _, c := range []struct {
		name          string
		err           error
		outcome, text string
	}{
		{"done", nil, "done", ""},
		{"cancelled", context.Canceled, "cancelled", ""},
		{"wrapped cancel", fmt.Errorf("turn: %w", context.Canceled), "cancelled", ""},
		{"denied", &agent.DeniedError{Tool: "shell", Summary: "ls"}, "denied", ""},
		{"parked", &agent.ParkedError{ToolUseID: "t1"}, "parked", ""},
		{"parked in a subagent", fmt.Errorf("subagent: %w", tools.ErrParked), "parked", ""},
		{"error", errors.New("boom"), "error", "boom"},
		{"timeout", context.DeadlineExceeded, "error", context.DeadlineExceeded.Error()},
	} {
		if outcome, text := runOutcome(c.err); outcome != c.outcome || text != c.text {
			t.Errorf("%s: got %q, %q; want %q, %q", c.name, outcome, text, c.outcome, c.text)
		}
	}
}

type writerFunc func([]byte)

func (f writerFunc) Write(p []byte) (int, error) {
	f(p)
	return len(p), nil
}

func TestRunControl_SessionFileIsCompleteAtRunEnd(t *testing.T) {
	dir := t.TempDir()
	reply := strings.Repeat("reply ", 1<<19) + "the-end"
	a := headlessApp(t, dir, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: reply}, turnEnd("end_turn"),
	}})
	ends := 0
	stdout := writerFunc(func(line []byte) {
		if !bytes.HasPrefix(line, []byte(`{"type":"run_end"`)) {
			return
		}
		ends++
		if !strings.Contains(readText(t, filepath.Join(dir, "s.jsonl")), "the-end") {
			t.Error("the reply is not in the session file at run_end")
		}
	})
	stdin := strings.NewReader(`{"type":"user_message","content":"go"}` + "\n")
	if code := runControl(a, "ask", "", stdin, stdout, io.Discard); code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
	if ends != 1 {
		t.Errorf("%d run_end lines, want 1", ends)
	}
}

func TestRunControl_NotSavedNoticeBeforeRunEnd(t *testing.T) {
	a := headlessApp(t, t.TempDir(), &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})
	stdout := &bytes.Buffer{}
	out := writerFunc(func(line []byte) {
		if bytes.Contains(line, []byte(`"kind":"run_done"`)) {
			a.writer.Emit(42)
		}
		stdout.Write(line)
	})
	stdin := strings.NewReader(`{"type":"user_message","content":"go"}` + "\n")
	runControl(a, "ask", "", stdin, out, io.Discard)
	notice := strings.Index(stdout.String(), `"notice":"session not saved`)
	end := strings.Index(stdout.String(), `{"type":"run_end"`)
	if notice < 0 || end < notice {
		t.Errorf("notice at %d, run_end at %d; want the notice first:\n%s", notice, end, stdout)
	}
}

func TestRunControl_ClassifierFailure(t *testing.T) {
	a := headlessApp(t, t.TempDir(), &llmtest.Client{})
	a.settings.AutoMode = &config.AutoModeConfig{Model: "missing"}
	var stdout, stderr bytes.Buffer
	if code := runControl(a, "ask", "", strings.NewReader(""), &stdout, &stderr); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "autoMode.model") {
		t.Errorf("stdout = %q, stderr = %q; want only the error on stderr", &stdout, &stderr)
	}
}

type holdClient struct{ llmtest.Client }

func (c *holdClient) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	last := req.Messages[len(req.Messages)-1]
	if last.Content[len(last.Content)-1].Text != "hold" {
		return c.Client.Stream(ctx, req)
	}
	ch := make(chan common.StreamEvent)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

func TestRunControl_CancelHitsItsOwnRun(t *testing.T) {
	client := &holdClient{llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}}}
	a := headlessApp(t, t.TempDir(), client)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	code := make(chan int, 1)
	go func() {
		code <- runControl(a, "ask", "", inR, outW, io.Discard)
		_ = outW.Close()
	}()
	timer := time.AfterFunc(time.Minute, func() { _ = outW.CloseWithError(errors.New("timed out")) })
	defer timer.Stop()

	out := bufio.NewReader(outR)
	send := func(lines string) {
		t.Helper()
		go func() { _, _ = io.WriteString(inW, lines) }()
	}
	next := func(types ...string) map[string]any {
		t.Helper()
		for {
			raw, err := out.ReadBytes('\n')
			if err != nil {
				t.Fatalf("read stdout: %v", err)
			}
			var line map[string]any
			if err := json.Unmarshal(raw, &line); err != nil {
				t.Fatalf("line %s: %v", raw, err)
			}
			for _, typ := range types {
				if line["type"] == typ {
					return line
				}
			}
		}
	}
	message := func(text string) string { return `{"type":"user_message","content":"` + text + `"}` + "\n" }

	for i := range 100 {
		send(message("hold") + `{"type":"cancel"}` + "\n" + `{"type":"cancel"}` + "\n")
		if end := next("run_end"); end["outcome"] != "cancelled" {
			t.Fatalf("round %d: a cancelled run ended with %v", i, end)
		}

		send(message("quick") + `{"ref":"c2","type":"cancel"}` + "\n")
		for cancelRead, ended := false, false; !cancelRead || !ended; {
			switch line := next("reply", "run_end"); {
			case line["type"] == "run_end":
				ended = true
			case line["ref"] == "c2":
				cancelRead = true
			}
		}

		send(message("quick"))
		if end := next("run_end"); end["outcome"] != "done" {
			t.Fatalf("round %d: the run after a late cancel ended with %v", i, end)
		}
	}
	_ = inW.Close()
	if _, err := io.Copy(io.Discard, out); err != nil {
		t.Error(err)
	}
	if c := <-code; c != exitOK {
		t.Errorf("exit code = %d, want %d", c, exitOK)
	}
}

func TestOpenSession_ControlOpensParked(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	parkedSession(t, home, cwd)
	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	if err := a.openSession(openOptions{id: "old1", headless: true, control: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	closeStartupSession(t, a)
	if a.sess.Parked == nil || !a.resumed {
		t.Errorf("parked = %v, resumed = %v; want the parked session", a.sess.Parked, a.resumed)
	}
}
