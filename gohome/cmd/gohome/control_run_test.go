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
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type controlProc struct {
	mainProc
	t      *testing.T
	stdin  io.WriteCloser
	stdout io.ReadCloser
	lines  chan string
	seen   []string
	ready  map[string]any
}

func (w *ptyWorld) control(t *testing.T, args ...string) *controlProc {
	t.Helper()
	cmd := w.command(append([]string{"--control"}, args...)...)
	p := &controlProc{mainProc: mainProc{w: w, cmd: cmd, done: make(chan struct{})}, t: t, lines: make(chan string, 10000)}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var err error
	if p.stdout, err = cmd.StdoutPipe(); err != nil {
		t.Fatal(err)
	}
	if p.stdin, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	go func() {
		r := bufio.NewReader(p.stdout)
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
		_ = cmd.Process.Kill()
		<-p.done
		if t.Failed() {
			t.Logf("lines of gohome --control %v:\n%s\nstderr:\n%s", args, strings.Join(p.seen, ""), &stderr)
			w.printLog(t)
		}
	})
	p.ready = p.next()
	if p.ready["type"] != "ready" {
		t.Fatalf("first line = %v, want ready", p.ready)
	}
	return p
}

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

func (p *controlProc) send(v map[string]any) {
	p.t.Helper()
	if reply := p.ask(v); reply["ok"] != true {
		p.t.Fatalf("reply to %v = %v, want ok", v, reply)
	}
}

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

func (p *controlProc) waitRequest(n int) string {
	p.t.Helper()
	p.waitRequests(p.t, n)
	return p.w.model.requests()[n-1]
}

func (p *controlProc) answer(a string) {
	p.t.Helper()
	p.w.model.answer(p.t, a)
}

func (p *controlProc) waitRunEnd(outcome string) map[string]any {
	p.t.Helper()
	end := p.waitFor("type", "run_end")
	if end["outcome"] != outcome || end["session_id"] != p.ready["session_id"] {
		p.t.Fatalf("run_end = %v, want outcome %s of session %v", end, outcome, p.ready["session_id"])
	}
	return end
}

func (p *controlProc) allow(tool string) map[string]any {
	p.t.Helper()
	req := p.waitFor("type", "approval_request")
	if req["tool"] != tool {
		p.t.Fatalf("approval request = %v, want one for %s", req, tool)
	}
	p.send(map[string]any{"type": "approval_response", "id": req["id"], "decision": "allow"})
	return req
}

func (p *controlProc) signal(sig syscall.Signal) {
	p.t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		p.t.Fatal(err)
	}
}

func (p *controlProc) crash() {
	_ = p.stdout.Close()
	_ = p.stdin.Close()
}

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
}

func (p *controlProc) quit() {
	p.t.Helper()
	_ = p.stdin.Close()
	p.waitExit(exitOK)
	p.w.requireEnd(p.t, "exit")
}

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
		p.message("message-" + text)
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
	p.message("again")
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
	p.answer(sseShell("t2", "touch marker"))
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

func TestControl_AllowAlwaysNotSaved(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	file := filepath.Join(w.cwd, ".gohome", "whitelist.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := w.control(t)
	p.message("go")
	p.answer(sseShell("t1", "touch marker"))
	p.waitFor("type", "approval_request")
	p.send(map[string]any{"type": "approval_response", "id": "t1", "decision": "allow_always"})
	notice := fmt.Sprint(p.waitFor("kind", "notice")["notice"])
	if !strings.Contains(notice, "rule was not saved") || !strings.Contains(notice, file+": invalid character") {
		t.Errorf("notice = %q, want the file and the cause", notice)
	}
	p.waitFor("kind", "tool_result")
	if _, err := os.Stat(w.marker()); err != nil {
		t.Errorf("the call did not run once: %v", err)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_Question(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t, "--yolo")
	if p.ready["mode"] != "yolo" {
		t.Errorf("mode = %v, want yolo", p.ready["mode"])
	}
	p.message("go")
	p.answer(sseCall("t1", "question", askDatabase))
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

func TestControl_DenyStopReturnsSteer(t *testing.T) {
	t.Parallel()
	p := newPTYWorld(t).control(t)
	main := p.ready["session_id"]
	denyWithSteer := func(session any) {
		t.Helper()
		req := p.waitFor("type", "approval_request")
		if req["session_id"] != session {
			t.Fatalf("approval request = %v, want one of session %v", req, session)
		}
		p.send(map[string]any{"type": "steer", "session_id": session, "content": "steer-text"})
		p.send(map[string]any{"type": "approval_response", "id": req["id"], "decision": "deny_stop"})
		if line := p.waitFor("type", "steer_returned"); line["content"] != "steer-text" || line["session_id"] != session {
			t.Errorf("steer_returned = %v, want the steer of session %v", line, session)
		}
	}
	p.message("go")
	p.answer(sseCall("s1", "subagent", `{"task":"child-task"}`))
	p.allow("subagent")
	child := p.waitFor("kind", "session_started")["sessionID"]
	p.answer(sseShell("t1", "touch marker"))
	denyWithSteer(child)
	p.waitRequest(3)
	p.answer(sseShell("t2", "touch marker"))
	denyWithSteer(main)
	p.waitRunEnd("denied")

	p.message("next")
	if body := p.waitRequest(4); strings.Contains(body, "steer-text") {
		t.Errorf("request 4 = %s, want no steer", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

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

func TestControl_SubagentRuleNotSaved(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	file := filepath.Join(w.cwd, ".gohome", "whitelist.json")
	if err := os.MkdirAll(file, 0o700); err != nil {
		t.Fatal(err)
	}
	p := w.control(t)
	p.message("go")
	p.answer(sseCall("s1", "subagent", `{"task":"child-task"}`))
	p.allow("subagent")
	child := p.waitFor("kind", "session_started")["sessionID"]
	p.answer(sseShell("t1", "touch marker"))
	req := p.waitFor("type", "approval_request")
	p.send(map[string]any{"type": "approval_response", "id": req["id"], "decision": "allow_always"})
	own, main := p.waitFor("kind", "notice"), p.waitFor("kind", "notice")
	if own["sessionID"] != child || main["sessionID"] != p.ready["session_id"] ||
		main["notice"] != fmt.Sprintf("Subagent %v: %v", child, own["notice"]) {
		t.Errorf("notices = %v and %v, want one of the subagent, then one of the main session that names it", own, main)
	}
	p.waitRequest(3)
	p.answer(sseText("child-reply"))
	p.waitRequest(4)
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

func TestControl_ImageWithBlankText(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	p := w.control(t)
	p.send(map[string]any{"type": "user_message", "content": " \n", "images": []string{src}})
	body := p.waitRequest(1)
	p.answer(sseText("a picture"))
	p.waitRunEnd("done")
	p.quit()
	if !strings.Contains(body, "data:image/") {
		t.Errorf("request 1 has no image: %s", body)
	}
	if strings.Contains(body, `" \n"`) {
		t.Errorf("request 1 holds the blank text: %s", body)
	}
	sess, err := session.Load(w.session(t).Path)
	if err != nil {
		t.Fatal(err)
	}
	if first := sess.History[0].Content; len(first) != 1 || first[0].Kind != common.BlockImage {
		t.Errorf("first message = %+v, want the image only", first)
	}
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
	if err := os.WriteFile(filepath.Join(w.home, "denylist.json"), []byte(`{"Shel":["x"]}`), 0o600); err != nil {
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
	if all := strings.Join(warnings, "\n"); !strings.Contains(all, "whitelist") || !strings.Contains(all, `unknown key "Shel"`) || !strings.Contains(all, "no description, skipped") {
		t.Errorf("warnings = %q, want them for the whitelist, the denylist and the skill", warnings)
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
		prompt  bool
		outcome string
		code    int
		reason  string
	}{
		{"SIGTERM at a prompt parks", syscall.SIGTERM, true, "parked", exitOK, "parked"},
		{"SIGTERM without a prompt cancels", syscall.SIGTERM, false, "cancelled", exitInterrupted, "exit"},
		{"SIGINT at a prompt cancels", syscall.SIGINT, true, "cancelled", exitInterrupted, "exit"},
		{"SIGINT without a prompt cancels", syscall.SIGINT, false, "cancelled", exitInterrupted, "exit"},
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
			p.waitExit(c.code)
			w.requireEnd(t, c.reason)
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

func TestControl_SignalWhileIdle(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			savedSession(t, w.home, w.cwd)
			p := w.control(t, "--session", "old1")
			p.signal(sig)
			p.waitExit(exitInterrupted)
			w.requireEnd(t, "exit")
		})
	}
}

var leaveWays = []struct {
	name  string
	leave func(p *controlProc)
	reads bool
}{
	{"stdin closed", func(p *controlProc) { _ = p.stdin.Close() }, true},
	{"exit", func(p *controlProc) { p.send(map[string]any{"type": "exit"}) }, true},
	{"crash", (*controlProc).crash, false},
}

const askDatabase = `{"questions":[{"label":"Database","question":"Which one?","options":[{"label":"sqlite-pick"},{"label":"postgres-pick"}]}]}`

func (w *ptyWorld) requireParkedAt(t *testing.T, id string) {
	t.Helper()
	w.requireEnd(t, "parked")
	if s, err := session.Load(w.session(t).Path); err != nil || s.Parked == nil || s.Parked.ToolUseID != id {
		t.Errorf("loaded session: %+v, err %v; want it parked at %s", s, err, id)
	}
}

func (p *controlProc) startChildApproval() {
	p.t.Helper()
	p.message("please-go")
	p.answer(sseCall("s1", "subagent", `{"task":"child-task"}`))
	p.allow("subagent")
	p.answer(p.w.shellCall())
	p.waitFor("type", "approval_request")
}

func TestControl_CallerGone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		start func(p *controlProc)
		idle  bool
		check func(w *ptyWorld, t *testing.T)
	}{
		{"idle", func(p *controlProc) {
			p.message("go")
			p.answer(sseText("done"))
			p.waitRunEnd("done")
		}, true, func(w *ptyWorld, t *testing.T) { w.requireEnd(t, "exit") }},
		{"at an approval", func(p *controlProc) {
			p.message("go")
			p.answer(p.w.shellCall())
			p.waitFor("type", "approval_request")
		}, false, (*ptyWorld).requireParked},
		{"at a question", func(p *controlProc) {
			p.message("go")
			p.answer(sseCall("t1", "question", askDatabase))
			p.waitFor("type", "question_request")
		}, false, (*ptyWorld).requireParked},
		{"at an approval of a subagent", (*controlProc).startChildApproval, false,
			func(w *ptyWorld, t *testing.T) { w.requireParkedAt(t, "s1") }},
	} {
		for _, way := range leaveWays {
			t.Run(c.name+", "+way.name, func(t *testing.T) {
				t.Parallel()
				w := newPTYWorld(t)
				p := w.control(t)
				c.start(p)
				n := len(w.model.requests())
				way.leave(p)
				if way.reads && !c.idle {
					p.waitRunEnd("parked")
				}
				p.waitExit(exitOK)
				c.check(w, t)
				if got := len(w.model.requests()); got != n {
					t.Errorf("%d model requests after the caller left, want none", got-n)
				}
				if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the call ran without approval (stat err %v)", err)
				}
			})
		}
	}
}

func (p *controlProc) startHeldShell() (release func()) {
	p.t.Helper()
	hold := filepath.Join(p.w.cwd, "hold")
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		p.t.Fatal(err)
	}
	p.message("go")
	p.answer(sseShell("t1", "touch marker; while [ -e hold ]; do sleep 0.02; done; echo tool-output-42"))
	p.allow("shell")
	p.waitUntil(p.t, "the start of the command", func() bool {
		_, err := os.Stat(p.w.marker())
		return err == nil
	})
	return func() {
		if err := os.Remove(hold); err != nil {
			p.t.Fatal(err)
		}
	}
}

func TestControl_CallerGoneDuringShellCommand(t *testing.T) {
	t.Parallel()
	for _, way := range leaveWays {
		t.Run(way.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.control(t)
			release := p.startHeldShell()
			way.leave(p)
			p.waitBackground(t, "park")
			release()
			if body := p.waitRequest(2); !strings.Contains(body, "tool-output-42") {
				t.Errorf("request 2 = %s, want the result of the command", body)
			}
			p.answer(sseShell("t2", "echo second-call"))
			if way.reads {
				p.waitFor("kind", "tool_result")
				p.waitRunEnd("parked")
			}
			p.waitExit(exitOK)
			w.requireParkedAt(t, "t2")
		})
	}
}

func TestControl_DetachedYolo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, tool, input string }{
		{"config write", "write", `{"path":".gohome/settings.json","content":"{}"}`},
		{"sudo", "shell", `{"command":"sudo -n touch marker"}`},
		{"question", "question", askDatabase},
	} {
		t.Run("parks at "+c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.control(t, "--yolo")
			p.message("go")
			p.waitRequest(1)
			p.crash()
			p.waitBackground(t, "yolo")
			p.answer(sseCall("t1", c.tool, c.input))
			p.waitExit(exitOK)
			w.requireParked(t)
			if _, err := os.Stat(filepath.Join(w.cwd, ".gohome", "settings.json")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the settings were written (stat err %v)", err)
			}
		})
	}

	t.Run("runs to its end", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.control(t)
		p.send(map[string]any{"type": "set_mode", "mode": "yolo"})
		p.message("go")
		p.waitRequest(1)
		p.crash()
		p.waitBackground(t, "yolo")
		p.answer(sseShell("t1", "(yes; echo yes-ended-with-$? >&2) | head -n 1"))
		if body := p.waitRequest(2); !strings.Contains(body, "yes-ended-with-141") {
			t.Errorf("request 2 = %s, want yes ended by SIGPIPE", body)
		}
		p.answer(sseText("all-finished"))
		p.waitExit(exitOK)
		if !strings.Contains(readText(t, w.session(t).Path), "all-finished") {
			t.Error("the last reply is not in the session file")
		}
		w.requireEnd(t, "exit")
	})
}

func TestControl_SignalToDetachedRun(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.control(t)
			p.startHeldShell()
			p.crash()
			p.waitBackground(t, "park")
			p.signal(sig)
			p.waitExit(exitInterrupted)
			w.requireEnd(t, "exit")
			if text := readText(t, w.session(t).Path); !strings.Contains(text, "shell: cancelled") {
				t.Errorf("the command was not cancelled:\n%s", text)
			}
		})
	}
}

func TestControl_HangupWithCaller(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("go")
	p.waitRequest(1)
	p.signal(syscall.SIGHUP)
	p.answer(w.shellCall())
	p.allow("shell")
	p.waitRequest(2)
	if info, live, err := session.ReadLock(w.session(t).Path); err != nil || !live || info.Mode != session.LockForeground {
		t.Errorf("lock = %+v, live %v, err %v; want it in the foreground", info, live, err)
	}
	p.answer(sseText("all-finished"))
	if ev := p.waitFor("kind", "token_delta"); ev["textDelta"] != "all-finished" {
		t.Errorf("token_delta = %v, want the reply", ev)
	}
	p.waitRunEnd("done")
	p.signal(syscall.SIGHUP)
	p.message("again")
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_HangupAndCallerGone(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	release := p.startHeldShell()
	p.signal(syscall.SIGHUP)
	p.crash()
	p.waitBackground(t, "park")
	release()
	if body := p.waitRequest(2); !strings.Contains(body, "tool-output-42") {
		t.Errorf("request 2 = %s, want the result of the command", body)
	}
	p.answer(sseShell("t2", "echo second-call"))
	p.waitExit(exitOK)
	w.requireParkedAt(t, "t2")
}

func TestControl_CallerGoneThenSIGTERM(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.control(t)
			p.message("go")
			p.answer(w.shellCall())
			p.waitFor("type", "approval_request")
			_ = p.stdin.Close()
			if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Fatal(err)
			}
			p.waitRunEnd("parked")
			p.waitExit(exitOK)
			w.requireParked(t)
		})
	}
}

func TestControl_ParkTwice(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("please-go")
	p.answer(sseShell("t1", "echo ran >> marker; echo tool-output-42"))
	p.waitFor("type", "approval_request")
	p.crash()
	p.waitExit(exitOK)
	w.requireParked(t)

	reopen := func() {
		t.Helper()
		p = w.control(t, "--session", w.session(t).ID)
		if p.ready["parked"] != true {
			t.Errorf("ready = %v, want the parked session", p.ready)
		}
	}
	for _, seen := range []bool{true, false} {
		reopen()
		if seen {
			if req := p.waitFor("type", "approval_request"); req["id"] != "t1" {
				t.Errorf("approval request = %v, want call t1", req)
			}
		}
		p.crash()
		p.waitExit(exitOK)
		w.requireParked(t)
	}

	reopen()
	if req := p.allow("shell"); req["id"] != "t1" {
		t.Errorf("approval request = %v, want call t1", req)
	}
	if body := p.waitRequest(2); !strings.Contains(body, "tool-output-42") || strings.Count(body, "please-go") != 1 {
		t.Errorf("request 2 = %s, want the tool result and the message once", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
	if got := readText(t, w.marker()); got != "ran\n" {
		t.Errorf("marker = %q, want one run of the call", got)
	}
}

func TestControl_ReopenParkedSubagent(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.startChildApproval()
	p.crash()
	p.waitExit(exitOK)
	w.requireParkedAt(t, "s1")

	p = w.control(t, "--session", w.session(t).ID)
	if req := p.allow("shell"); req["id"] != "t1" || req["session_id"] == p.ready["session_id"] {
		t.Errorf("approval request = %v, want call t1 of the subagent", req)
	}
	if body := p.waitRequest(3); !strings.Contains(body, "tool-output-42") {
		t.Errorf("request 3 = %s, want the result of the subagent's call", body)
	}
	p.answer(sseText("child-reply"))
	if body := p.waitRequest(4); !strings.Contains(body, "child-reply") {
		t.Errorf("request 4 = %s, want the reply of the subagent", body)
	}
	p.answer(sseText("done"))
	p.waitRunEnd("done")
	p.quit()
}

func TestControl_DetachedUnreadSteer(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	p.message("go")
	p.waitRequest(1)
	p.send(map[string]any{"type": "steer", "content": "steer-text"})
	_ = p.stdin.Close()
	p.waitBackground(t, "park")
	p.answer(modelError)
	if line := p.waitFor("type", "steer_returned"); line["content"] != "steer-text" || line["session_id"] != p.ready["session_id"] {
		t.Errorf("steer_returned = %v, want the steer of the main session", line)
	}
	p.waitRunEnd("error")
	p.waitExit(exitOK)
	w.requireEnd(t, "exit")
	if n := len(w.model.requests()); n != 1 {
		t.Errorf("%d model requests, want 1", n)
	}
}

func TestControl_MessageThenGone(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	if _, err := io.WriteString(p.stdin, `{"type":"user_message","content":"last-words"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	p.crash()
	if body := p.waitRequest(1); !strings.Contains(body, "last-words") {
		t.Errorf("request 1 = %s, want the message", body)
	}
	p.waitBackground(t, "park")
	p.answer(sseText("all-finished"))
	p.waitExit(exitOK)
	if !strings.Contains(readText(t, w.session(t).Path), "all-finished") {
		t.Error("the reply is not in the session file")
	}
	w.requireEnd(t, "exit")
}

func TestControl_StartFailures(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		args  string
		setup func(t *testing.T, w *ptyWorld)
		code  int
		want  string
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
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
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

func TestControl_SignalWhileTheParkedCallIsChecked(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		sig     syscall.Signal
		outcome string
		code    int
	}{
		{syscall.SIGTERM, "parked", exitOK},
		{syscall.SIGINT, "cancelled", exitInterrupted},
	} {
		t.Run(c.sig.String(), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			parkedSession(t, w.home, w.cwd)
			p := w.control(t, "--session", "old1", "--auto")
			p.waitRequest(1)
			p.signal(c.sig)
			p.waitRunEnd(c.outcome)
			p.waitExit(c.code)
			if s, err := session.Load(w.session(t).Path); err != nil || (s.Parked != nil) != (c.outcome == "parked") {
				t.Errorf("loaded session: %+v, err %v; want outcome %s", s, err, c.outcome)
			}
		})
	}
}

func TestControl_SIGTERMRightAfterReopen(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			parkedSession(t, w.home, w.cwd)
			p := w.control(t, "--session", "old1")
			time.Sleep(time.Duration(i) * 200 * time.Microsecond)
			p.signal(syscall.SIGTERM)
			for line := p.next(); line != nil; line = p.next() {
				if line["type"] == "run_end" && line["outcome"] != "parked" {
					t.Errorf("run_end = %v, want parked", line)
				}
			}
			p.waitExit(exitOK)
			if s, err := session.Load(w.session(t).Path); err != nil || s.Parked == nil {
				t.Errorf("loaded session: %+v, err %v; want it parked", s, err)
			}
			w.requireEnd(t, "parked")
		})
	}
}
