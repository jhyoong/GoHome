package control

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const waitLimit = 10 * time.Second

// caller is the program at the other end of the pipes.
type caller struct {
	t     *testing.T
	fe    *Frontend
	stdin *io.PipeWriter
	lines chan map[string]any

	// One value per call of the hook.
	cancels, detached, ended chan struct{}
	modes                    chan string
}

// newCaller starts a Frontend for the session "main" and reads its lines.
func newCaller(t *testing.T, sudoPassword string, parked bool) *caller {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &caller{
		t:        t,
		fe:       New(inR, outW, "main", sudoPassword),
		stdin:    inW,
		lines:    make(chan map[string]any, 1000),
		cancels:  make(chan struct{}, 10),
		detached: make(chan struct{}, 10),
		ended:    make(chan struct{}, 1000),
		modes:    make(chan string, 10),
	}
	go func() {
		defer close(c.lines)
		r := bufio.NewReader(outR)
		for {
			raw, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var line map[string]any
			if err := json.Unmarshal(raw, &line); err != nil {
				line = map[string]any{"not JSON": string(raw)}
			}
			c.lines <- line
		}
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		_ = outW.Close()
	})
	c.fe.Start(Hooks{
		Cancel: func() { c.cancels <- struct{}{} },
		SetMode: func(mode string) error {
			if mode == "auto" {
				return errors.New("no classifier")
			}
			c.modes <- mode
			return nil
		},
		Detached: func() { c.detached <- struct{}{} },
		Ended:    func() { c.ended <- struct{}{} },
	}, parked)
	return c
}

func (c *caller) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.stdin, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

// next returns the next line from gohome.
func (c *caller) next() map[string]any {
	c.t.Helper()
	return recv(c.t, c.lines, "a line")
}

// want reads the next line and checks the given fields. A nil value means that
// the field must be absent.
func (c *caller) want(fields map[string]any) map[string]any {
	c.t.Helper()
	line := c.next()
	for k, v := range fields {
		if !reflect.DeepEqual(line[k], v) {
			c.t.Fatalf("line = %v, want %s = %v", line, k, v)
		}
	}
	return line
}

func (c *caller) wantOK(ref string) {
	c.t.Helper()
	c.want(map[string]any{"type": "reply", "ref": ref, "ok": true, "code": nil, "error": nil})
}

func (c *caller) wantRefused(ref, code string) {
	c.t.Helper()
	line := c.want(map[string]any{"type": "reply", "ref": ref, "ok": false, "code": code})
	if text, _ := line["error"].(string); text == "" {
		c.t.Errorf("reply %v has no error text", line)
	}
}

// startRun sends a message and takes it as the agent would.
func (c *caller) startRun() {
	c.t.Helper()
	c.send(`{"ref":"start","type":"user_message","content":"go"}`)
	c.wantOK("start")
	if in, err := c.fe.AwaitUserInput(c.ctx()); err != nil || in.Text != "go" {
		c.t.Fatalf("AwaitUserInput = %+v, %v", in, err)
	}
}

func (c *caller) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	c.t.Cleanup(cancel)
	return ctx
}

func (c *caller) wantDone() {
	c.t.Helper()
	if in, err := c.fe.AwaitUserInput(c.ctx()); !errors.Is(err, ErrDone) {
		c.t.Fatalf("AwaitUserInput = %+v, %v; want ErrDone", in, err)
	}
}

func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v, ok := <-ch:
		if !ok {
			t.Fatalf("closed while waiting for %s", what)
		}
		return v
	case <-time.After(waitLimit):
		t.Fatalf("timed out waiting for %s", what)
	}
	panic("unreachable")
}

type approvalResult struct {
	dec guard.ApprovalDecision
	err error
}

// ask requests an approval as the agent would, and reads the request line.
func (c *caller) ask(ctx context.Context, req guard.ApprovalRequest) (map[string]any, <-chan approvalResult) {
	c.t.Helper()
	res := make(chan approvalResult, 1)
	go func() {
		dec, err := c.fe.RequestApproval(ctx, req)
		res <- approvalResult{dec, err}
	}()
	return c.want(map[string]any{"type": "approval_request", "id": req.ToolUseID}), res
}

type questionResult struct {
	answers []tools.Answer
	err     error
}

func (c *caller) askQuestion(ctx context.Context) <-chan questionResult {
	c.t.Helper()
	res := make(chan questionResult, 1)
	go func() {
		answers, err := c.fe.AskUser(ctx, tools.QuestionRequest{SessionID: "main", ToolUseID: "q1", Questions: []tools.Question{
			{Label: "Database", Question: "Which?", Options: []tools.QuestionOption{{Label: "SQLite"}, {Label: "Postgres"}}},
			{Label: "Name", Question: "What name?", Options: []tools.QuestionOption{}},
		}})
		res <- questionResult{answers, err}
	}()
	line := c.want(map[string]any{"type": "question_request", "id": "q1", "session_id": "main"})
	if qs, _ := line["questions"].([]any); len(qs) != 2 {
		c.t.Fatalf("request = %v, want two questions", line)
	}
	return res
}

func shellReq(command, suggested string) guard.ApprovalRequest {
	input, _ := json.Marshal(map[string]string{"command": command})
	return guard.ApprovalRequest{
		SessionID: "main", ToolUseID: "c1", Tool: "shell", Input: input, Summary: command, SuggestedPattern: suggested,
	}
}

func TestInputLines(t *testing.T) {
	dir := t.TempDir()
	picture := filepath.Join(dir, "a.png")
	imagetest.WritePNG(t, picture, 4, 4)

	const idle, running = false, true
	cases := []struct {
		name    string
		running bool
		line    string
		code    string // "" when the line is accepted
		text    string // part of the error text
	}{
		{"message", idle, `"type":"user_message","content":"hi"`, "", ""},
		{"message with an image only", idle, `"type":"user_message","images":[` + quote(picture) + `]`, "", ""},
		{"message during a run", running, `"type":"user_message","content":"hi"`, "running", "a run is active"},
		{"empty message", idle, `"type":"user_message"`, "invalid", "empty"},
		{"blank message", idle, `"type":"user_message","content":" \n"`, "invalid", "empty"},
		{"missing image", idle, `"type":"user_message","content":"x","images":[` + quote(filepath.Join(dir, "no.png")) + `]`, "invalid", "no.png"},
		{"compact", idle, `"type":"compact"`, "", ""},
		{"compact during a run", running, `"type":"compact"`, "running", "a run is active"},
		{"steer", running, `"type":"steer","content":"hi"`, "", ""},
		{"steer to the main session by id", running, `"type":"steer","content":"hi","session_id":"main"`, "", ""},
		{"steer when idle", idle, `"type":"steer","content":"hi"`, "idle", "no run"},
		{"steer to an unknown session", running, `"type":"steer","content":"hi","session_id":"main-sub-1"`, "idle", "not running"},
		{"empty steer", running, `"type":"steer","content":" "`, "invalid", "empty"},
		{"cancel", running, `"type":"cancel"`, "", ""},
		{"cancel when idle", idle, `"type":"cancel"`, "idle", "no run"},
		{"mode when idle", idle, `"type":"set_mode","mode":"yolo"`, "", ""},
		{"mode during a run", running, `"type":"set_mode","mode":"ask"`, "", ""},
		{"mode that fails", idle, `"type":"set_mode","mode":"auto"`, "invalid", "no classifier"},
		{"unknown mode", idle, `"type":"set_mode","mode":"fast"`, "invalid", "ask, auto or yolo"},
		{"approval that is not open", running, `"type":"approval_response","id":"c1","decision":"allow"`, "stale", "not open"},
		{"question that is not open", running, `"type":"question_response","id":"q1","answers":[]`, "stale", "not open"},
		{"unknown type", idle, `"type":"hello"`, "invalid", "unknown type"},
		{"no type", idle, `"content":"hi"`, "invalid", "unknown type"},
		{"wrong type of a field", idle, `"type":"user_message","content":5`, "invalid", "content"},
		{"exit", idle, `"type":"exit"`, "", ""},
		{"exit during a run", running, `"type":"exit"`, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCaller(t, "", false)
			if tc.running {
				c.startRun()
			}
			c.send(`{"ref":"r",` + tc.line + `}`)
			if tc.code == "" {
				c.wantOK("r")
				return
			}
			line := c.want(map[string]any{"type": "reply", "ref": "r", "ok": false, "code": tc.code})
			if text, _ := line["error"].(string); !strings.Contains(text, tc.text) {
				t.Errorf("error = %q, want it to contain %q", text, tc.text)
			}
		})
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// A line that is not a JSON object has no ref to give back, but still gets one
// reply, and the next line is read.
func TestInputLines_NotAnObject(t *testing.T) {
	for _, raw := range []string{`{"type":"user_message"`, `hello`, `[]`, `5`, `null`, ``} {
		c := newCaller(t, "", false)
		c.send(raw)
		c.want(map[string]any{"type": "reply", "ref": nil, "ok": false, "code": "invalid"})
		c.send(`{"ref":"2","type":"user_message","content":"hi"}`)
		c.wantOK("2")
	}
}

func TestAcceptedInputReachesTheAgent(t *testing.T) {
	picture := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, picture, 4, 4)
	long := strings.Repeat("x", 3<<20) // longer than any buffer on the way

	c := newCaller(t, "", false)
	for _, tc := range []struct {
		line  string
		check func(in agent.UserInput) bool
	}{
		{`{"ref":"r","type":"user_message","content":"look","images":[` + quote(picture) + `]}`, func(in agent.UserInput) bool {
			return in.Text == "look" && len(in.Images) == 1 && in.Images[0].Source() == picture
		}},
		{`{"ref":"r","type":"user_message","content":" \n","images":[` + quote(picture) + `]}`, func(in agent.UserInput) bool {
			return in.Text == "" && len(in.Images) == 1
		}},
		{`{"ref":"r","type":"user_message","content":"` + long + `"}`, func(in agent.UserInput) bool { return in.Text == long }},
		{`{"ref":"r","type":"compact"}`, func(in agent.UserInput) bool { return in.Compact }},
	} {
		c.send(tc.line)
		c.wantOK("r")
		in, err := c.fe.AwaitUserInput(c.ctx())
		if err != nil || !tc.check(in) {
			t.Fatalf("AwaitUserInput after %.80s = %.80v, %v", tc.line, in, err)
		}
		c.fe.RunEnded("done", "")
		c.want(map[string]any{"type": "run_end", "session_id": "main", "outcome": "done", "error": nil})
	}
}

func TestStart_Parked(t *testing.T) {
	c := newCaller(t, "", true)
	c.send(`{"ref":"1","type":"user_message","content":"hi"}`)
	c.wantRefused("1", "running")
	if in, err := c.fe.AwaitUserInput(c.ctx()); err != nil || !in.ResumeParked {
		t.Fatalf("AwaitUserInput = %+v, %v; want ResumeParked", in, err)
	}
}

func TestAwaitUserInput_Cancelled(t *testing.T) {
	c := newCaller(t, "", false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.fe.AwaitUserInput(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestModeAndCancelCallTheHooks(t *testing.T) {
	c := newCaller(t, "", false)
	c.send(`{"ref":"1","type":"set_mode","mode":"yolo"}`)
	c.wantOK("1")
	if mode := recv(t, c.modes, "a mode"); mode != "yolo" {
		t.Errorf("mode = %q", mode)
	}
	// The run is accepted, and the agent has not taken it yet.
	c.send(`{"ref":"2","type":"user_message","content":"go"}`)
	c.wantOK("2")
	c.send(`{"ref":"3","type":"cancel"}`)
	c.wantOK("3")
	recv(t, c.cancels, "the cancel")
}

// The caller relies on this order: a reply comes before every line of the run
// it starts, and after run_end a new message is always accepted.
func TestOrder(t *testing.T) {
	c := newCaller(t, "", false)
	ctx := c.ctx()
	go func() {
		for {
			if _, err := c.fe.AwaitUserInput(ctx); err != nil {
				return
			}
			c.fe.Emit("main", agent.Event{Kind: agent.EventSending})
			if _, err := c.fe.RequestApproval(ctx, shellReq("ls", "")); err != nil {
				return
			}
			c.fe.Emit("main", agent.Event{Kind: agent.EventToolStarted, ToolCallID: "c1"})
			c.fe.RunEnded("done", "")
		}
	}()
	for i := range 200 {
		ref := fmt.Sprint(i)
		c.send(`{"ref":"` + ref + `","type":"user_message","content":"go"}`)
		c.wantOK(ref)
		c.want(map[string]any{"kind": "sending", "sessionID": "main"})
		c.want(map[string]any{"type": "approval_request"})
		c.send(`{"ref":"a","type":"approval_response","id":"c1","decision":"allow"}`)
		c.wantOK("a")
		c.want(map[string]any{"kind": "tool_started"})
		c.want(map[string]any{"type": "run_end"})
		if len(c.ended) != i+1 {
			t.Fatalf("Ended ran %d times before run_end %d", len(c.ended), i+1)
		}
	}
}

// A call that a new mode allows must not write its events before the reply to
// set_mode.
func TestOrder_SetMode(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	outR, outW := io.Pipe()
	defer func() { _ = outW.Close() }()
	fe := New(inR, outW, "main", "")
	set := make(chan struct{}, 1)
	fe.Start(Hooks{
		SetMode: func(string) error {
			go func() {
				fe.Emit("main", agent.Event{Kind: agent.EventToolStarted})
				set <- struct{}{}
			}()
			select {
			case <-set:
				t.Error("the event was written before the reply")
			case <-time.After(20 * time.Millisecond): // time for a wrong order to show
			}
			return nil
		},
		Detached: func() {},
	}, false)
	go func() { _, _ = io.WriteString(inW, `{"ref":"1","type":"set_mode","mode":"yolo"}`+"\n") }()
	r := bufio.NewReader(outR)
	first, err := r.ReadString('\n')
	if err != nil || !strings.Contains(first, `"reply"`) {
		t.Errorf("first line = %q, %v; want the reply", first, err)
	}
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	recv(t, set, "the event")
}

type writerFunc func(p []byte)

func (w writerFunc) Write(p []byte) (int, error) {
	w(p)
	return len(p), nil
}

// A message that is sent at the moment run_end can be read is accepted.
func TestOrder_MessageAtRunEnd(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	replies := make(chan string, 2)
	fe := New(inR, writerFunc(func(p []byte) {
		if bytes.Contains(p, []byte("run_end")) {
			_, _ = io.WriteString(inW, `{"ref":"2","type":"user_message","content":"next"}`+"\n")
			time.Sleep(20 * time.Millisecond) // time for a wrong order to show
			return
		}
		replies <- string(p)
	}), "main", "")
	fe.Start(Hooks{Ended: func() {}, Detached: func() {}}, false)
	_, _ = io.WriteString(inW, `{"ref":"1","type":"user_message","content":"go"}`+"\n")
	recv(t, replies, "the first reply")
	if _, err := fe.AwaitUserInput(context.Background()); err != nil {
		t.Fatal(err)
	}
	fe.RunEnded("done", "")
	if got := recv(t, replies, "the second reply"); !strings.Contains(got, `"ok":true`) {
		t.Errorf("reply = %s, want the message accepted", got)
	}
}

func TestRunEnded_Error(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	c.fe.RunEnded("error", "no model")
	c.want(map[string]any{"type": "run_end", "session_id": "main", "outcome": "error", "error": "no model"})
}

func TestSteer_Delivered(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	c.send(`{"ref":"1","type":"steer","content":"first"}`)
	c.wantOK("1")
	c.send(`{"ref":"2","type":"steer","content":"second"}`)
	c.wantRefused("2", "waiting")

	if got := recv(t, c.fe.SteerCh(), "the steer"); got != "first" {
		t.Fatalf("steer = %q", got)
	}
	// Taken from the channel but not in the history yet: still waiting.
	c.send(`{"ref":"3","type":"steer","content":"second"}`)
	c.wantRefused("3", "waiting")

	c.fe.Emit("main", agent.Event{Kind: agent.EventSteerDelivered, SteerText: "first"})
	c.want(map[string]any{"kind": "steer_delivered", "steerText": "first"})
	c.send(`{"ref":"4","type":"steer","content":"second"}`)
	c.wantOK("4")
	if got := recv(t, c.fe.SteerCh(), "the steer"); got != "second" {
		t.Fatalf("steer = %q", got)
	}
	c.fe.Emit("main", agent.Event{Kind: agent.EventSteerDelivered, SteerText: "second"})
	c.want(map[string]any{"kind": "steer_delivered"})
	c.fe.RunEnded("done", "")
	c.want(map[string]any{"type": "run_end"}) // nothing to return
}

func TestSteer_ReturnedAtTheEndOfARun(t *testing.T) {
	for _, taken := range []bool{false, true} {
		t.Run(fmt.Sprintf("taken by the agent %v", taken), func(t *testing.T) {
			c := newCaller(t, "", false)
			c.startRun()
			c.send(`{"ref":"1","type":"steer","content":"late"}`)
			c.wantOK("1")
			if taken { // a cancel can come between the read and the delivery
				recv(t, c.fe.SteerCh(), "the steer")
			}
			c.fe.RunEnded("cancelled", "")
			c.want(map[string]any{"type": "steer_returned", "session_id": "main", "content": "late"})
			c.want(map[string]any{"type": "run_end", "outcome": "cancelled"})

			// The next run neither reads it nor returns it again.
			c.startRun()
			select {
			case got := <-c.fe.SteerCh():
				t.Errorf("the next run read %q", got)
			default:
			}
			c.fe.RunEnded("done", "")
			c.want(map[string]any{"type": "run_end", "outcome": "done"})
		})
	}
}

func TestSteer_Subagent(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	child := func(id string, kind agent.EventKind) {
		c.fe.Emit(id, agent.Event{Kind: kind, ParentSessionID: "main"})
	}
	child("main-sub-1", agent.EventSessionStarted)
	c.want(map[string]any{"kind": "session_started", "sessionID": "main-sub-1"})

	c.send(`{"ref":"1","type":"steer","session_id":"main-sub-1","content":"for the child"}`)
	c.wantOK("1")
	// Each session has its own steer.
	c.send(`{"ref":"2","type":"steer","content":"for the parent"}`)
	c.wantOK("2")
	c.send(`{"ref":"3","type":"steer","session_id":"main-sub-1","content":"more"}`)
	c.wantRefused("3", "waiting")
	c.send(`{"ref":"4","type":"steer","session_id":"main-sub-2","content":"x"}`)
	c.wantRefused("4", "idle")

	if got := recv(t, c.fe.ChildSteerCh(), "the steer"); got != "for the child" {
		t.Fatalf("child steer = %q", got)
	}
	child("main-sub-1", agent.EventSteerDelivered)
	c.want(map[string]any{"kind": "steer_delivered", "sessionID": "main-sub-1"})
	c.send(`{"ref":"5","type":"steer","session_id":"main-sub-1","content":"too late"}`)
	c.wantOK("5")

	child("main-sub-1", agent.EventSessionEnded)
	c.want(map[string]any{"type": "steer_returned", "session_id": "main-sub-1", "content": "too late"})
	c.want(map[string]any{"kind": "session_ended", "sessionID": "main-sub-1"})
	c.send(`{"ref":"6","type":"steer","session_id":"main-sub-1","content":"x"}`)
	c.wantRefused("6", "idle")

	child("main-sub-2", agent.EventSessionStarted)
	c.want(map[string]any{"kind": "session_started", "sessionID": "main-sub-2"})
	select {
	case got := <-c.fe.ChildSteerCh():
		t.Errorf("the next subagent read %q", got)
	default:
	}
	c.fe.RunEnded("done", "")
	c.want(map[string]any{"type": "steer_returned", "session_id": "main", "content": "for the parent"})
	c.want(map[string]any{"type": "run_end"})
}

// A subagent that panics sends no session_ended.
func TestSteer_SubagentWithoutAnEnd(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	c.fe.Emit("main-sub-1", agent.Event{Kind: agent.EventSessionStarted})
	c.want(map[string]any{"kind": "session_started"})
	c.send(`{"ref":"1","type":"steer","session_id":"main-sub-1","content":"lost"}`)
	c.wantOK("1")
	c.fe.RunEnded("done", "")
	c.want(map[string]any{"type": "steer_returned", "session_id": "main-sub-1", "content": "lost"})
	c.want(map[string]any{"type": "run_end"})
	c.startRun()
	c.send(`{"ref":"2","type":"steer","session_id":"main-sub-1","content":"x"}`)
	c.wantRefused("2", "idle")
}

func TestApproval_Request(t *testing.T) {
	sudo := shellReq("sudo ls", "^sudo ls$")
	sudo.NeedsSudoPassword = true
	sudoNoRule := shellReq("sudo ls; ls", "")
	sudoNoRule.NeedsSudoPassword = true
	passwordOnly := shellReq("sudo ls", "")
	passwordOnly.NeedsSudoPassword, passwordOnly.PasswordOnly = true, true
	config := guard.ApprovalRequest{SessionID: "main", ToolUseID: "c1", Tool: "write", Summary: "x", ConfigWrite: true}
	flagged := shellReq("rm x", "")
	flagged.AutoReason, flagged.AutoError, flagged.Dir = "deletes", "bad", "/tmp"

	cases := []struct {
		name     string
		password string
		req      guard.ApprovalRequest
		want     map[string]any
	}{
		{"plain", "", shellReq("go test ./...", "^go test"), map[string]any{
			"session_id": "main", "tool": "shell", "summary": "go test ./...", "input": map[string]any{"command": "go test ./..."},
			"needs_sudo_password": false, "password_only": false, "auto_reason": "", "auto_error": "", "dir": "",
			"suggested_pattern": "^go test", "can_allow_always": true}},
		{"flagged by auto mode", "", flagged, map[string]any{
			"auto_reason": "deletes", "auto_error": "bad", "dir": "/tmp", "suggested_pattern": "", "can_allow_always": true}},
		{"sudo", "", sudo, map[string]any{"needs_sudo_password": true, "can_allow_always": true}},
		{"sudo with a known password", "pw", sudo, map[string]any{"needs_sudo_password": false, "can_allow_always": true}},
		{"sudo without a rule to save", "", sudoNoRule, map[string]any{"needs_sudo_password": true, "can_allow_always": false}},
		{"password only", "", passwordOnly, map[string]any{"password_only": true, "needs_sudo_password": true, "can_allow_always": false}},
		{"config write", "", config, map[string]any{"input": nil, "can_allow_always": false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCaller(t, tc.password, false)
			c.startRun()
			line, _ := c.ask(c.ctx(), tc.req)
			for k, v := range tc.want {
				if got, ok := line[k]; !ok || !reflect.DeepEqual(got, v) {
					t.Errorf("%s = %v (present %v), want %v", k, got, ok, v)
				}
			}
		})
	}
}

// Each case answers one prompt: first with a line that is refused (when code
// is set), which leaves it open, or with the line under test.
func TestApproval_Decisions(t *testing.T) {
	plain := shellReq("go test ./...", "^go test")
	noRule := shellReq("ls; ls", "")
	sudo := shellReq("sudo ls", "^sudo ls$")
	sudo.NeedsSudoPassword = true
	sudoNoRule := shellReq("sudo ls; ls", "")
	sudoNoRule.NeedsSudoPassword = true
	passwordOnly := shellReq("sudo ls", "")
	passwordOnly.NeedsSudoPassword, passwordOnly.PasswordOnly = true, true
	call := func(tool, suggested string) guard.ApprovalRequest {
		return guard.ApprovalRequest{SessionID: "main", ToolUseID: "c1", Tool: tool, Input: json.RawMessage(`{}`), SuggestedPattern: suggested}
	}
	config := call("write", "")
	config.ConfigWrite = true
	const broad = `^node build\\.js` // allowed, but a prefix of other scripts

	cases := []struct {
		name     string
		password string // known to gohome
		req      guard.ApprovalRequest
		answer   string
		code     string
		want     guard.ApprovalDecision
	}{
		{"allow", "", plain, `"decision":"allow"`, "", guard.ApprovalDecision{Outcome: guard.AllowOnce}},
		{"allow ignores a password that is not needed", "pw", plain, `"decision":"allow","sudo_password":"x"`, "", guard.ApprovalDecision{Outcome: guard.AllowOnce}},
		{"allow sudo", "", sudo, `"decision":"allow","sudo_password":"x"`, "", guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: "x"}},
		{"allow sudo without a password", "", sudo, `"decision":"allow"`, "invalid", guard.ApprovalDecision{}},
		{"allow sudo with a known password", "pw", sudo, `"decision":"allow"`, "", guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: "pw"}},
		{"allow password only", "", passwordOnly, `"decision":"allow","sudo_password":"x"`, "", guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: "x"}},
		{"allow password only without it", "", passwordOnly, `"decision":"allow"`, "invalid", guard.ApprovalDecision{}},

		{"always, suggested pattern", "", plain, `"decision":"allow_always"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "^go test"}},
		{"always, own pattern", "", plain, `"decision":"allow_always","pattern":"go (test|vet)"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "^go (test|vet)"}},
		{"always, no pattern to use", "", noRule, `"decision":"allow_always"`, "invalid", guard.ApprovalDecision{}},
		{"always, blank pattern", "", plain, `"decision":"allow_always","pattern":" "`, "invalid", guard.ApprovalDecision{}},
		{"always, interpreter pattern", "", plain, `"decision":"allow_always","pattern":"^bash","allow_broad":true`, "invalid", guard.ApprovalDecision{}},
		{"always, broad pattern", "", plain, `"decision":"allow_always","pattern":"` + broad + `"`, "broad_pattern", guard.ApprovalDecision{}},
		{"always, broad pattern allowed", "", plain, `"decision":"allow_always","pattern":"` + broad + `","allow_broad":true`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: `^node build\.js`}},
		{"always, config write", "", config, `"decision":"allow_always"`, "invalid", guard.ApprovalDecision{}},
		{"always, password only", "", passwordOnly, `"decision":"allow_always","sudo_password":"x"`, "invalid", guard.ApprovalDecision{}},
		{"always, sudo", "", sudo, `"decision":"allow_always","sudo_password":"x"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "^sudo ls$", SudoPassword: "x"}},
		{"always, sudo without a password", "", sudo, `"decision":"allow_always"`, "invalid", guard.ApprovalDecision{}},
		{"always, sudo, suggested pattern sent back", "", sudo, `"decision":"allow_always","sudo_password":"x","pattern":"^sudo ls$"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "^sudo ls$", SudoPassword: "x"}},
		{"always, sudo with its own pattern", "", sudo, `"decision":"allow_always","sudo_password":"x","pattern":"^sudo ls"`, "invalid", guard.ApprovalDecision{}},
		{"always, sudo without a rule", "", sudoNoRule, `"decision":"allow_always","sudo_password":"x","pattern":"^sudo ls"`, "invalid", guard.ApprovalDecision{}},
		{"always, host", "", call("web_fetch", "go.dev"), `"decision":"allow_always"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "go.dev"}},
		{"always, own host", "", call("web_fetch", "go.dev"), `"decision":"allow_always","pattern":"*.Go.dev"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "*.go.dev"}},
		{"always, not a host", "", call("web_fetch", "go.dev"), `"decision":"allow_always","pattern":"https://go.dev/x"`, "invalid", guard.ApprovalDecision{}},
		{"always, no host to use", "", call("web_fetch", ""), `"decision":"allow_always"`, "invalid", guard.ApprovalDecision{}},
		{"always, empty host", "", call("web_fetch", ""), `"decision":"allow_always","pattern":"","allow_broad":true`, "invalid", guard.ApprovalDecision{}},
		{"always, own host without a suggestion", "", call("web_fetch", ""), `"decision":"allow_always","pattern":"go.dev"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "go.dev"}},
		{"always, whole tool", "", call("edit", ""), `"decision":"allow_always"`, "", guard.ApprovalDecision{Outcome: guard.AllowAlways}},
		{"always, pattern for a whole tool", "", call("edit", ""), `"decision":"allow_always","pattern":"src/"`, "invalid", guard.ApprovalDecision{}},

		{"deny", "", plain, `"decision":"deny"`, "", guard.ApprovalDecision{Outcome: guard.DenyContinue}},
		{"deny sudo needs no password", "", sudo, `"decision":"deny"`, "", guard.ApprovalDecision{Outcome: guard.DenyContinue}},
		{"deny with a message", "", plain, `"decision":"deny_steer","content":"use make"`, "", guard.ApprovalDecision{Outcome: guard.DenySteer, SteerMessage: "use make"}},
		{"deny with an empty message", "", plain, `"decision":"deny_steer","content":" "`, "invalid", guard.ApprovalDecision{}},
		{"deny and stop", "", plain, `"decision":"deny_stop"`, "", guard.ApprovalDecision{Outcome: guard.Deny}},
		{"unknown decision", "", plain, `"decision":"maybe"`, "invalid", guard.ApprovalDecision{}},
		{"no decision", "", plain, `"sudo_password":"x"`, "invalid", guard.ApprovalDecision{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCaller(t, tc.password, false)
			c.startRun()
			_, res := c.ask(c.ctx(), tc.req)
			c.send(`{"ref":"1","type":"approval_response","id":"c1",` + tc.answer + `}`)
			want := tc.want
			if tc.code != "" {
				c.wantRefused("1", tc.code)
				// The prompt is still open.
				c.send(`{"ref":"1","type":"approval_response","id":"c1","decision":"deny"}`)
				want = guard.ApprovalDecision{Outcome: guard.DenyContinue}
			}
			c.wantOK("1")
			if got := recv(t, res, "the decision"); got.err != nil || got.dec != want {
				t.Errorf("decision = %+v, %v; want %+v", got.dec, got.err, want)
			}
			// It closed when the answer was accepted.
			c.send(`{"ref":"2","type":"approval_response","id":"c1","decision":"allow"}`)
			c.wantRefused("2", "stale")
		})
	}
}

// A URL that is not valid has no host to suggest. Allowing it always must not
// save a rule for every URL.
func TestApproval_NoRuleForEveryURL(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	file := filepath.Join(t.TempDir(), "whitelist.json")
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, file)
	if err != nil {
		t.Fatal(err)
	}
	g := guard.NewGuard(wl, c.fe, nil)
	ctx := tools.WithToolUseID(c.ctx(), "c1")
	done := make(chan error, 1)
	go func() {
		_, err := g.Check(ctx, "main", "web_fetch", json.RawMessage(`{"url":"not a url"}`))
		done <- err
	}()
	c.want(map[string]any{"type": "approval_request", "id": "c1", "suggested_pattern": ""})
	c.send(`{"ref":"1","type":"approval_response","id":"c1","decision":"allow_always"}`)
	c.wantRefused("1", "invalid")
	c.send(`{"ref":"2","type":"approval_response","id":"c1","decision":"deny"}`)
	c.wantOK("2")
	if err := recv(t, done, "the guard"); err != nil {
		t.Fatal(err)
	}
	if wl.Allows("web_fetch", []byte(`{"url":"https://go.dev"}`)) {
		t.Error("every URL is allowed now")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the project whitelist was written (stat: %v)", err)
	}
}

func TestPrompt_StaleAnswers(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	_, res := c.ask(c.ctx(), shellReq("ls", ""))
	c.send(`{"ref":"1","type":"approval_response","id":"other","decision":"allow"}`)
	c.wantRefused("1", "stale")
	c.send(`{"ref":"2","type":"question_response","id":"c1","decision":"deny_stop"}`)
	c.wantRefused("2", "stale")
	c.send(`{"ref":"3","type":"approval_response","id":"c1","decision":"allow"}`)
	c.wantOK("3")
	recv(t, res, "the decision")

	question := c.askQuestion(c.ctx())
	c.send(`{"ref":"4","type":"approval_response","id":"q1","decision":"allow"}`)
	c.wantRefused("4", "stale")
	c.send(`{"ref":"5","type":"question_response","id":"q1","decision":"deny_stop"}`)
	c.wantOK("5")
	recv(t, question, "the answer")
}

func TestPasswordOnly_KnownPassword(t *testing.T) {
	req := shellReq("sudo ls", "")
	req.NeedsSudoPassword, req.PasswordOnly = true, true
	want := guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: "pw"}
	c := newCaller(t, "pw", false)
	c.startRun()
	if dec, err := c.fe.RequestApproval(c.ctx(), req); err != nil || dec != want {
		t.Errorf("with a caller: %+v, %v", dec, err)
	}
	_ = c.stdin.Close()
	recv(t, c.detached, "Detached")
	if dec, err := c.fe.RequestApproval(c.ctx(), req); err != nil || dec != want {
		t.Errorf("without a caller: %+v, %v", dec, err)
	}
	c.fe.RunEnded("done", "")
	c.want(map[string]any{"type": "run_end"}) // no approval_request before it
}

func TestQuestion(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	res := c.askQuestion(c.ctx())
	for _, bad := range []string{
		`"answers":[{"text":"x"}]`,
		`"answers":[{"selected":["MySQL"]},{}]`,
		`"answers":[{"selected":["SQLite","Postgres"]},{}]`,
		`"decision":"maybe"`,
		`"answers":"SQLite"`,
	} {
		c.send(`{"ref":"1","type":"question_response","id":"q1",` + bad + `}`)
		c.wantRefused("1", "invalid")
	}
	c.send(`{"ref":"2","type":"question_response","id":"q1","answers":[{"selected":["SQLite"]},{"text":" users "}]}`)
	c.wantOK("2")
	want := []tools.Answer{{Selected: []string{"SQLite"}}, {Text: "users"}}
	if got := recv(t, res, "the answers"); got.err != nil || !reflect.DeepEqual(got.answers, want) {
		t.Errorf("answers = %+v, %v; want %+v", got.answers, got.err, want)
	}

	res = c.askQuestion(c.ctx())
	c.send(`{"ref":"3","type":"question_response","id":"q1","decision":"deny_stop"}`)
	c.wantOK("3")
	if got := recv(t, res, "the stop"); !errors.Is(got.err, tools.ErrStopRun) {
		t.Errorf("err = %v, want ErrStopRun", got.err)
	}
}

func TestPrompt_CancelledRun(t *testing.T) {
	c := newCaller(t, "", false)
	c.startRun()
	ctx, cancel := context.WithCancel(context.Background())
	_, res := c.ask(ctx, shellReq("ls", ""))
	cancel()
	if got := recv(t, res, "the end of the prompt"); !errors.Is(got.err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", got.err)
	}
	c.send(`{"ref":"1","type":"approval_response","id":"c1","decision":"allow"}`)
	c.wantRefused("1", "stale")

	// No prompt is shown after the cancel.
	if _, err := c.fe.RequestApproval(ctx, shellReq("ls", "")); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if _, err := c.fe.AskUser(ctx, tools.QuestionRequest{}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	c.fe.RunEnded("cancelled", "")
	c.want(map[string]any{"type": "run_end"})
}

// leave is each way a caller can go away.
var leave = map[string]func(c *caller){
	"stdin closed": func(c *caller) { _ = c.stdin.Close() },
	"exit": func(c *caller) {
		c.send(`{"ref":"exit","type":"exit"}`)
		c.wantOK("exit")
	},
	"read error": func(c *caller) { _ = c.stdin.CloseWithError(errors.New("broken")) },
}

func TestCallerLeaves(t *testing.T) {
	for name, goAway := range leave {
		t.Run(name, func(t *testing.T) {
			t.Run("idle", func(t *testing.T) {
				c := newCaller(t, "", false)
				goAway(c)
				c.wantDone()
				c.wantDetached(0)
			})
			t.Run("after a run", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.startRun()
				c.fe.RunEnded("done", "")
				c.want(map[string]any{"type": "run_end"})
				goAway(c)
				c.wantDone()
				c.wantDetached(0)
			})
			t.Run("approval open", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.startRun()
				_, res := c.ask(c.ctx(), shellReq("ls", ""))
				goAway(c)
				if got := recv(t, res, "the park"); !errors.Is(got.err, tools.ErrParked) {
					t.Errorf("err = %v, want ErrParked", got.err)
				}
				c.fe.RunEnded("parked", "")
				c.want(map[string]any{"type": "run_end", "outcome": "parked"})
				c.wantDone()
				c.wantDetached(0)
			})
			t.Run("question open", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.startRun()
				res := c.askQuestion(c.ctx())
				goAway(c)
				if got := recv(t, res, "the park"); !errors.Is(got.err, tools.ErrParked) {
					t.Errorf("err = %v, want ErrParked", got.err)
				}
				c.wantDetached(0)
			})
			t.Run("during a run", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.startRun()
				goAway(c)
				recv(t, c.detached, "Detached")
				// Both kinds of prompt park at once, and show nothing.
				if _, err := c.fe.RequestApproval(c.ctx(), shellReq("ls", "")); !errors.Is(err, tools.ErrParked) {
					t.Errorf("approval: err = %v, want ErrParked", err)
				}
				if _, err := c.fe.AskUser(c.ctx(), tools.QuestionRequest{}); !errors.Is(err, tools.ErrParked) {
					t.Errorf("question: err = %v, want ErrParked", err)
				}
				c.fe.RunEnded("parked", "")
				c.want(map[string]any{"type": "run_end"})
				c.wantDone()
				c.wantDetached(0) // not a second time
			})
			t.Run("message just accepted", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.send(`{"ref":"1","type":"user_message","content":"last"}`)
				c.wantOK("1")
				goAway(c)
				recv(t, c.detached, "Detached")
				if in, err := c.fe.AwaitUserInput(c.ctx()); err != nil || in.Text != "last" {
					t.Fatalf("AwaitUserInput = %+v, %v; want the message", in, err)
				}
				c.fe.RunEnded("done", "")
				c.want(map[string]any{"type": "run_end"})
				c.wantDone()
				c.wantDetached(0)
			})
			t.Run("steer not read", func(t *testing.T) {
				c := newCaller(t, "", false)
				c.startRun()
				c.send(`{"ref":"1","type":"steer","content":"late"}`)
				c.wantOK("1")
				goAway(c)
				recv(t, c.detached, "Detached")
				c.fe.RunEnded("done", "")
				c.want(map[string]any{"type": "steer_returned", "content": "late"})
				c.want(map[string]any{"type": "run_end"})
				c.wantDone()
			})
		})
	}
}

// wantDetached checks that Detached was not called more often than the test
// already saw. The caller has made sure that the leave was handled.
func (c *caller) wantDetached(n int) {
	c.t.Helper()
	if len(c.detached) != n {
		c.t.Errorf("Detached was called %d times more than wanted", len(c.detached)-n)
	}
}

// An answer that was sent before stdin closed wins, and the run goes on
// detached.
func TestCallerLeaves_AnswerWins(t *testing.T) {
	for range 50 {
		c := newCaller(t, "", false)
		c.startRun()
		_, res := c.ask(c.ctx(), shellReq("ls", ""))
		c.send(`{"ref":"1","type":"approval_response","id":"c1","decision":"allow"}`)
		_ = c.stdin.Close()
		c.wantOK("1")
		if got := recv(t, res, "the decision"); got.err != nil || got.dec.Outcome != guard.AllowOnce {
			t.Fatalf("decision = %+v, %v; want allow", got.dec, got.err)
		}
		recv(t, c.detached, "Detached")
	}
}

func TestLastLineWithoutNewline(t *testing.T) {
	var out bytes.Buffer
	detached := make(chan struct{}, 2)
	fe := New(strings.NewReader(`{"ref":"1","type":"user_message","content":"hi"}`), &out, "main", "")
	fe.Start(Hooks{Detached: func() { detached <- struct{}{} }}, false)
	recv(t, detached, "Detached")
	if in, err := fe.AwaitUserInput(context.Background()); err != nil || in.Text != "hi" {
		t.Errorf("AwaitUserInput = %+v, %v", in, err)
	}
	if got, want := out.String(), `{"type":"reply","ref":"1","ok":true}`+"\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestTerminate(t *testing.T) {
	t.Run("no prompt", func(t *testing.T) {
		c := newCaller(t, "", false)
		if c.fe.Terminate() {
			t.Error("Terminate reported a park while idle")
		}
		c.startRun()
		if c.fe.Terminate() {
			t.Error("Terminate reported a park without a prompt")
		}
	})
	t.Run("prompt open", func(t *testing.T) {
		c := newCaller(t, "", false)
		c.startRun()
		_, res := c.ask(c.ctx(), shellReq("ls", ""))
		if !c.fe.Terminate() {
			t.Error("Terminate did not park the prompt")
		}
		if got := recv(t, res, "the park"); !errors.Is(got.err, tools.ErrParked) {
			t.Errorf("err = %v, want ErrParked", got.err)
		}
		if !c.fe.Terminate() {
			t.Error("a second Terminate did not report the park")
		}
		c.fe.RunEnded("parked", "")
		c.want(map[string]any{"type": "run_end", "outcome": "parked"})
		// gohome is about to exit, so nothing new may start.
		c.send(`{"ref":"1","type":"user_message","content":"more"}`)
		c.wantRefused("1", "running")
		c.wantDone()
		c.wantDetached(0)
	})
	// Without the report, the SIGTERM would cancel the run that parks.
	t.Run("the caller left at a prompt", func(t *testing.T) {
		c := newCaller(t, "", false)
		c.startRun()
		_, res := c.ask(c.ctx(), shellReq("ls", ""))
		_ = c.stdin.Close()
		if got := recv(t, res, "the park"); !errors.Is(got.err, tools.ErrParked) {
			t.Errorf("err = %v, want ErrParked", got.err)
		}
		if !c.fe.Terminate() {
			t.Error("Terminate did not report the park")
		}
	})
	t.Run("a prompt after the caller left", func(t *testing.T) {
		c := newCaller(t, "", false)
		c.startRun()
		_ = c.stdin.Close()
		recv(t, c.detached, "Detached")
		if c.fe.Terminate() {
			t.Error("Terminate reported a park in a detached run without a prompt")
		}
		if _, err := c.fe.RequestApproval(c.ctx(), shellReq("ls", "")); !errors.Is(err, tools.ErrParked) {
			t.Errorf("err = %v, want ErrParked", err)
		}
		if !c.fe.Terminate() {
			t.Error("Terminate did not report the park")
		}
	})
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// A caller that crashed closes both pipes.
func TestBrokenStdout(t *testing.T) {
	r, w := io.Pipe()
	detached := make(chan struct{}, 1)
	fe := New(r, brokenWriter{}, "main", "")
	fe.Start(Hooks{Detached: func() { detached <- struct{}{} }, Ended: func() {}}, false)
	_, _ = io.WriteString(w, `{"type":"user_message","content":"hi"}`+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	defer cancel()
	if in, err := fe.AwaitUserInput(ctx); err != nil || in.Text != "hi" {
		t.Fatalf("AwaitUserInput = %+v, %v", in, err)
	}
	_ = w.Close()
	recv(t, detached, "Detached")
	fe.Emit("main", agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"})
	fe.RunEnded("done", "")
	if _, err := fe.AwaitUserInput(ctx); !errors.Is(err, ErrDone) {
		t.Errorf("err = %v, want ErrDone", err)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestPasswordIsNeverWritten(t *testing.T) {
	var log syncBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	const secret = "73915"
	c := newCaller(t, "known"+secret, false)
	c.startRun()
	req := shellReq("sudo ls", "^sudo ls$")
	req.NeedsSudoPassword = true
	line, res := c.ask(c.ctx(), req)
	seen := []map[string]any{line}
	for _, l := range []string{
		`{"type":"approval_response","id":"c1","decision":"allow","sudo_password":73915}`,
		`{"type":"approval_response","id":"c1","decision":"allow","sudo_password":"73915}`,
		`{"type":"approval_response","id":"c1","decision":"allow","sudo_password":"\73915"}`,
		`{"type":"approval_response","id":"c1","decision":"allow","allow_broad":"73915"}`,
		`{"type":"approval_response","id":"c1","decision":"73915"}`,
		`{"type":"73915"}`,
		`73915`,
		`"73915"`,
		`{"type":"approval_response","id":"c1","decision":"allow","sudo_password":"73915"}`,
	} {
		c.send(l)
		seen = append(seen, c.want(map[string]any{"type": "reply"}))
	}
	recv(t, res, "the decision")
	if text := fmt.Sprint(seen); strings.Contains(text, secret) {
		t.Errorf("the password is on stdout: %s", text)
	}
	if strings.Contains(log.String(), secret) {
		t.Errorf("the password is in the log: %s", log.String())
	}
}
