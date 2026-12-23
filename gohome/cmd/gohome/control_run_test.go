//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
)

// controlProc is the real main, run with --control, and the pipes to it.
type controlProc struct {
	t     *testing.T
	w     *ptyWorld
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan string // from stdout, closed at its end
	seen  []string    // the lines the test has read
	ready map[string]any
	done  chan struct{} // closed when the process has ended
	err   error         // from Wait, valid after done
}

// control starts gohome --control with args and reads the ready line. The
// process is killed when the test ends.
func (w *ptyWorld) control(t *testing.T, args ...string) *controlProc {
	t.Helper()
	cmd := w.command(append([]string{"--control"}, args...)...)
	p := &controlProc{t: t, w: w, cmd: cmd, lines: make(chan string, 10000), done: make(chan struct{})}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if p.stdin, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	go func() {
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadString('\n')
			if line != "" {
				p.lines <- line
			}
			if err != nil {
				break
			}
		}
		close(p.lines)
		p.err = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // does nothing when it has ended
		<-p.done
		if t.Failed() {
			t.Logf("lines of gohome --control %v:\n%s\nstderr:\n%s", args, strings.Join(p.seen, ""), &stderr)
		}
	})
	p.ready = p.next()
	if p.ready["type"] != "ready" {
		t.Fatalf("first line = %v, want ready", p.ready)
	}
	return p
}

// next returns the next line, or nil at the end of stdout.
func (p *controlProc) next() map[string]any {
	p.t.Helper()
	select {
	case raw, ok := <-p.lines:
		if !ok {
			return nil
		}
		p.seen = append(p.seen, raw)
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			p.t.Fatalf("line %q: %v", raw, err)
		}
		return line
	case <-time.After(ptyWait):
		p.t.Fatal("timed out waiting for a line")
	}
	return nil
}

// waitFor reads lines up to the first one with value in field, and returns it.
// A run_end on the way there fails the test.
func (p *controlProc) waitFor(field, value string) map[string]any {
	p.t.Helper()
	for {
		line := p.next()
		switch {
		case line == nil:
			p.t.Fatalf("stdout ended before %s %s", field, value)
		case line[field] == value:
			return line
		case line["type"] == "run_end":
			p.t.Fatalf("the run ended before %s %s: %v", field, value, line)
		}
	}
}

// send sends v as one line and checks that it is accepted.
func (p *controlProc) send(v map[string]any) {
	p.t.Helper()
	if reply := p.ask(v); reply["ok"] != true {
		p.t.Fatalf("reply to %v = %v, want ok", v, reply)
	}
}

// ask sends v as one line and returns the reply.
func (p *controlProc) ask(v map[string]any) map[string]any {
	p.t.Helper()
	ref := fmt.Sprintf("r%d", len(p.seen))
	v["ref"] = ref
	data, err := json.Marshal(v)
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.stdin.Write(append(data, '\n')); err != nil {
		p.t.Fatalf("write to stdin: %v", err)
	}
	return p.waitFor("ref", ref)
}

func (p *controlProc) message(text string) {
	p.t.Helper()
	p.send(map[string]any{"type": "user_message", "content": text})
}

// waitRequest waits for model request n (from 1) and returns its body.
func (p *controlProc) waitRequest(n int) string {
	p.t.Helper()
	deadline := time.Now().Add(ptyWait)
	for {
		if reqs := p.w.model.requests(); len(reqs) >= n {
			return reqs[n-1]
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("timed out waiting for model request %d", n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// answer sends the answer of the model to its next request.
func (p *controlProc) answer(a string) {
	p.t.Helper()
	p.w.model.answer(p.t, a)
}

// waitRunEnd waits for run_end and checks its outcome.
func (p *controlProc) waitRunEnd(outcome string) map[string]any {
	p.t.Helper()
	end := p.waitFor("type", "run_end")
	if end["outcome"] != outcome || end["session_id"] != p.ready["session_id"] {
		p.t.Fatalf("run_end = %v, want outcome %s of session %v", end, outcome, p.ready["session_id"])
	}
	return end
}

// allow waits for the approval request of a tool, allows it once and returns
// the request.
func (p *controlProc) allow(tool string) map[string]any {
	p.t.Helper()
	req := p.waitFor("type", "approval_request")
	if req["tool"] != tool {
		p.t.Fatalf("approval request = %v, want one for %s", req, tool)
	}
	p.send(map[string]any{"type": "approval_response", "id": req["id"], "decision": "allow"})
	return req
}

// signal sends sig to the process.
func (p *controlProc) signal(sig syscall.Signal) {
	p.t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		p.t.Fatal(err)
	}
}

// waitExit reads stdout to its end and checks the exit code.
func (p *controlProc) waitExit(code int) {
	p.t.Helper()
	for line := p.next(); line != nil; line = p.next() {
		if line["type"] == "run_end" {
			p.t.Errorf("another run ended: %v", line)
		}
	}
	select {
	case <-p.done:
	case <-time.After(ptyWait):
		p.t.Fatal("the process did not end")
	}
	if got := p.cmd.ProcessState.ExitCode(); got != code {
		p.t.Errorf("process ended with %v, want exit code %d", p.err, code)
	}
	sessiontest.CheckLive(p.t, p.w.session(p.t).Path, false)
}

// quit closes stdin with no run active and checks the end of the session.
func (p *controlProc) quit() {
	p.t.Helper()
	_ = p.stdin.Close()
	p.waitExit(exitOK)
	p.w.requireEnd(p.t, "exit")
}

// The tests below run the real main, against a fake model.

func TestControl_Messages(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	want := map[string]any{
		"type": "ready", "protocol": 1.0, "version": version, "pid": float64(p.cmd.Process.Pid),
		"session_id": p.ready["session_id"], "cwd": w.cwd, "model": "main", "context_window": 100000.0,
		"mode": "ask", "resumed": false, "parked": false, "skills": []any{},
	}
	if got, want := fmt.Sprint(p.ready), fmt.Sprint(want); got != want || p.ready["session_id"] == "" {
		t.Errorf("ready = %s, want %s", got, want)
	}

	for i, text := range []string{"one", "two", "three"} {
		p.message("message-" + text) // accepted right after run_end
		if req := p.waitRequest(i + 1); !strings.Contains(req, "message-"+text) {
			t.Errorf("request = %s, want the message", req)
		}
		if reply := p.ask(map[string]any{"type": "user_message", "content": "too early"}); reply["code"] != "running" {
			t.Errorf("reply to a message during a run = %v, want code running", reply)
		}
		p.answer(sseText("answer-" + text))
		if ev := p.waitFor("kind", "token_delta"); ev["textDelta"] != "answer-"+text {
			t.Errorf("token_delta = %v, want the reply", ev)
		}
		p.waitRunEnd("done")
		if !strings.Contains(readText(t, w.session(t).Path), "answer-"+text) {
			t.Errorf("run_end came before answer-%s was in the session file", text)
		}
	}
	if id := w.session(t).ID; p.ready["session_id"] != id {
		t.Errorf("session_id = %v, want %s", p.ready["session_id"], id)
	}
	p.quit()
}

func TestControl_FailedRun(t *testing.T) {
	t.Parallel()
	p := newPTYWorld(t).control(t)
	p.message("go")
	p.answer(modelError)
	if end := p.waitRunEnd("error"); end["error"] == nil {
		t.Errorf("run_end = %v, want the error text", end)
	}
	p.message("again") // the session goes on
	p.answer(sseText("fine"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_Approval(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("go")
	p.answer(sseShell("t1", "touch marker"))
	req := p.waitFor("type", "approval_request")
	if req["id"] != "t1" || req["can_allow_always"] != true || req["suggested_pattern"] == "" {
		t.Errorf("approval request = %v, want call t1 with a suggested pattern", req)
	}
	if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the call ran without approval (stat err %v)", err)
	}
	p.send(map[string]any{"type": "approval_response", "id": "t1", "decision": "allow_always"})
	p.waitFor("kind", "tool_started")
	p.waitFor("kind", "tool_result")
	if _, err := os.Stat(w.marker()); err != nil {
		t.Errorf("the allowed call did not run: %v", err)
	}
	p.answer(sseShell("t2", "touch marker")) // the saved rule allows it
	if ev := p.waitFor("kind", "tool_started"); ev["toolCallID"] != "t2" {
		t.Errorf("tool_started = %v, want call t2", ev)
	}
	p.answer(sseShell("t3", "echo other"))
	if req := p.waitFor("type", "approval_request"); req["id"] != "t3" {
		t.Errorf("approval request = %v, want call t3 only", req)
	}
	p.send(map[string]any{"type": "approval_response", "id": "t3", "decision": "deny_stop"})
	p.waitRunEnd("denied")
	p.quit()
}

func TestControl_Question(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t, "--yolo") // the tool is there in every mode, and yolo still asks
	if p.ready["mode"] != "yolo" {
		t.Errorf("mode = %v, want yolo", p.ready["mode"])
	}
	p.message("go")
	p.answer(sseCall("t1", "question", `{"questions":[{"label":"Database","question":"Which one?","options":[{"label":"sqlite-pick"},{"label":"postgres-pick"}]}]}`))
	if req := p.waitFor("type", "question_request"); req["id"] != "t1" {
		t.Errorf("question request = %v, want call t1", req)
	}
	p.send(map[string]any{"type": "question_response", "id": "t1", "answers": []any{map[string]any{"selected": []string{"postgres-pick"}}}})
	if body := p.waitRequest(2); !strings.Contains(body, "Database: postgres-pick") {
		t.Errorf("request 2 = %s, want the answer", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_Steer(t *testing.T) {
	t.Parallel()
	p := newPTYWorld(t).control(t)
	p.message("go")
	p.waitRequest(1)
	p.send(map[string]any{"type": "steer", "content": "steer-text"})
	p.answer(sseText("one"))
	if ev := p.waitFor("kind", "steer_delivered"); ev["steerText"] != "steer-text" {
		t.Errorf("steer_delivered = %v, want the steer", ev)
	}
	if body := p.waitRequest(2); !strings.Contains(body, "steer-text") {
		t.Errorf("request 2 = %s, want the steer", body)
	}
	p.answer(sseText("two"))
	p.waitRunEnd("done")
	p.quit()
}

// A cancel ends the run, not the process. The message is taken back, because
// nothing has happened yet.
func TestControl_Cancel(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("first-message")
	p.waitRequest(1)
	p.send(map[string]any{"type": "cancel"})
	if ev := p.waitFor("kind", "rewound"); ev["rewoundText"] != "first-message" {
		t.Errorf("rewound = %v, want the message", ev)
	}
	p.waitRunEnd("cancelled")
	if strings.Contains(readText(t, w.session(t).Path), "first-message") {
		t.Error("the cancelled message is still in the session file at run_end")
	}
	if reply := p.ask(map[string]any{"type": "cancel"}); reply["code"] != "idle" {
		t.Errorf("reply to a cancel without a run = %v, want code idle", reply)
	}

	p.message("second-message")
	if body := p.waitRequest(2); strings.Contains(body, "first-message") {
		t.Errorf("request 2 = %s, want no cancelled message", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_SubagentApproval(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("go")
	p.answer(sseCall("s1", "subagent", `{"task":"child-task"}`))
	p.allow("subagent")
	child := p.waitFor("kind", "session_started")["sessionID"]
	p.answer(w.shellCall())
	if req := p.allow("shell"); req["session_id"] != child || child == p.ready["session_id"] {
		t.Errorf("approval request = %v, want one of the subagent %v", req, child)
	}
	if body := p.waitRequest(3); !strings.Contains(body, "tool-output-42") {
		t.Errorf("request 3 = %s, want the result of the subagent's call", body)
	}
	p.answer(sseText("child-reply"))
	if ev := p.waitFor("kind", "session_ended"); ev["sessionID"] != child || ev["endReason"] != "done" {
		t.Errorf("session_ended = %v, want subagent %v done", ev, child)
	}
	if body := p.waitRequest(4); !strings.Contains(body, "child-reply") {
		t.Errorf("request 4 = %s, want the reply of the subagent", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_Compact(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	w.saveLongSession(t)
	p := w.control(t, "--session", "old1")
	if p.ready["resumed"] != true || p.ready["session_id"] != "old1" || p.ready["parked"] != false {
		t.Errorf("ready = %v, want the resumed session old1", p.ready)
	}
	p.send(map[string]any{"type": "compact"})
	p.waitFor("kind", "compacting")
	p.answer(sseText("short summary"))
	p.waitFor("kind", "compacted")
	p.waitRunEnd("done")
	if !strings.Contains(readText(t, w.session(t).Path), "short summary") {
		t.Error("the summary is not in the session file at run_end")
	}
	p.quit()
}

func TestControl_Images(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	p := w.control(t)
	p.send(map[string]any{"type": "user_message", "content": "look", "images": []string{src}})
	if ev := p.waitFor("kind", "user_images"); len(ev["images"].([]any)) != 1 {
		t.Errorf("user_images = %v, want one image", ev)
	}
	if body := p.waitRequest(1); !strings.Contains(body, "data:image/") {
		t.Errorf("request 1 has no image: %s", body)
	}
	p.answer(sseText("a picture"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_SetMode(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.send(map[string]any{"type": "set_mode", "mode": "auto"})
	p.message("go")
	p.answer(sseShell("t1", "echo in-auto-mode"))
	if body := p.waitRequest(2); !strings.Contains(body, "echo in-auto-mode") {
		t.Errorf("request 2 = %s, want the classifier request", body)
	}
	p.answer(sseText(`{"verdict":"safe","reason":""}`))
	if body := p.waitRequest(3); !strings.Contains(body, `in-auto-mode\n`) {
		t.Errorf("request 3 = %s, want the tool result", body)
	}
	// Also during a run.
	p.send(map[string]any{"type": "set_mode", "mode": "yolo"})
	p.answer(sseShell("t2", "echo in-yolo-mode"))
	p.waitRequest(4)
	p.send(map[string]any{"type": "set_mode", "mode": "ask"})
	p.answer(sseShell("t3", "echo in-ask-mode"))
	p.allow("shell")
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

// A parked session asks its call again, without an input line.
func TestControl_ParkedSession(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	start := session.SessionStart{ID: "old1", CWD: w.cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	writeSession(t, w.home, w.cwd, start, "please-go",
		shellCall("t1", "touch marker && echo tool-output-42"),
		session.Parked{ToolUseID: "t1"})
	p := w.control(t, "--resume")
	if p.ready["parked"] != true || p.ready["resumed"] != true {
		t.Errorf("ready = %v, want the parked session", p.ready)
	}
	if req := p.allow("shell"); req["id"] != "t1" {
		t.Errorf("approval request = %v, want call t1", req)
	}
	if body := p.waitRequest(1); !strings.Contains(body, "tool-output-42") || strings.Count(body, "please-go") != 1 {
		t.Errorf("request 1 = %s, want the tool result and the message once", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
	if s, err := session.Load(w.session(t).Path); err != nil || s.Parked != nil {
		t.Errorf("loaded session: %+v, err %v; want it not parked", s, err)
	}
}

// Skills and warnings of the start are for the caller too.
func TestControl_SkillsAndWarnings(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	for name, front := range map[string]string{"good": "description: does things", "broken": "name: broken"} {
		dir := filepath.Join(w.cwd, ".agents", "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\n"+front+"\n---\ntext\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(w.home, "whitelist.json"), []byte(`{"tools":["no-such-tool"],"shell":["("]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := w.control(t)
	if got, want := fmt.Sprint(p.ready["skills"]), "[map[description:does things name:good]]"; got != want {
		t.Errorf("skills = %s, want %s", got, want)
	}
	var warnings []string
	_ = p.stdin.Close()
	for line := p.next(); line != nil; line = p.next() {
		if line["type"] != "warning" {
			t.Errorf("line = %v, want a warning", line)
		}
		warnings = append(warnings, fmt.Sprint(line["message"]))
	}
	if all := strings.Join(warnings, "\n"); !strings.Contains(all, "whitelist") || !strings.Contains(all, "no description, skipped") {
		t.Errorf("warnings = %q, want one for the whitelist and one for the skill", warnings)
	}
	<-p.done
	if l, err := session.List(w.home, w.cwd); err != nil || len(l) != 0 {
		t.Errorf("sessions left = %v (err %v), want none: the session is blank", l, err)
	}
}

func TestControl_Signals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		sig     syscall.Signal
		prompt  bool // the signal comes at an open approval prompt, else during a model request
		outcome string
		code    int
	}{
		{"SIGTERM at a prompt parks", syscall.SIGTERM, true, "parked", exitOK},
		{"SIGTERM without a prompt cancels", syscall.SIGTERM, false, "cancelled", exitInterrupted},
		{"SIGINT at a prompt cancels", syscall.SIGINT, true, "cancelled", exitInterrupted},
		{"SIGINT without a prompt cancels", syscall.SIGINT, false, "cancelled", exitInterrupted},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.control(t)
			p.message("go")
			p.waitRequest(1)
			if c.prompt {
				p.answer(w.shellCall())
				p.waitFor("type", "approval_request")
			}
			p.signal(c.sig)
			p.waitRunEnd(c.outcome)
			p.waitExit(c.code) // with stdin still open
			if n := len(w.model.requests()); n != 1 {
				t.Errorf("%d model requests, want 1", n)
			}
			if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the call ran without approval (stat err %v)", err)
			}
			s, err := session.Load(w.session(t).Path)
			if err != nil {
				t.Fatal(err)
			}
			if parked := s.Parked != nil; parked != (c.outcome == "parked") {
				t.Errorf("session parked = %v after %s", parked, c.outcome)
			}
		})
	}
}

// When gohome cannot start, the reason is on stderr and stdout is empty.
func TestControl_StartFailures(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		args  string
		setup func(t *testing.T, w *ptyWorld)
		code  int
		want  string // on stderr
	}{
		{"with --prompt", "--prompt hi", nil, exitUsage, "--prompt cannot be used with --control"},
		{"with a flag that prints and exits", "--version", nil, exitUsage, "--version cannot be used with --control"},
		{"--auto and --yolo", "--auto --yolo", nil, exitUsage, "--auto and --yolo"},
		{"--resume and --session", "--resume --session old1", nil, exitUsage, "--resume and --session"},
		{"unknown session", "--session nope", nil, exitError, "nope"},
		{"broken settings", "", func(t *testing.T, w *ptyWorld) {
			writeGlobalSettings(t, w.userHome, "{")
		}, exitError, "run gohome in a terminal to repair it"},
		{"no model", "", func(t *testing.T, w *ptyWorld) {
			writeGlobalSettings(t, w.userHome, "{}")
		}, exitError, "no model configured"},
		{"open in the foreground", "--session old1", func(t *testing.T, w *ptyWorld) {
			holdLock(t, savedSession(t, w.home, w.cwd), session.LockForeground)
		}, exitError, "open in another gohome"},
		{"runs in the background", "--resume", func(t *testing.T, w *ptyWorld) {
			holdLock(t, savedSession(t, w.home, w.cwd), session.LockBackground)
		}, exitError, "running in the background"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			if c.setup != nil {
				c.setup(t, w)
			}
			cmd := w.command(append([]string{"--control"}, strings.Fields(c.args)...)...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr // stdin is empty
			timer := time.AfterFunc(ptyWait, func() { _ = cmd.Process.Kill() })
			defer timer.Stop()
			_ = cmd.Run()
			if got := cmd.ProcessState.ExitCode(); got != c.code {
				t.Errorf("exit code = %d, want %d", got, c.code)
			}
			if stdout.Len() != 0 || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("stdout = %q, stderr = %q; want only %q on stderr", &stdout, &stderr, c.want)
			}
		})
	}
}
