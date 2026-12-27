package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

func TestSessionCommandFlags(t *testing.T) {
	for _, c := range []struct {
		set     string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"cwd model", "", false},
		{"list-sessions", "list-sessions", false},
		{"cwd show-session", "show-session", false},
		{"cwd stop-session", "stop-session", false},
		{"delete-session", "delete-session", false},
		{"delete-session list-sessions", "", true},
		{"list-sessions model", "", true},
		{"show-session version", "", true},
		{"prompt stop-session", "", true},
	} {
		got, err := sessionCommand(strings.Fields(c.set))
		if (err != nil) != c.wantErr || (err == nil && got != c.want) {
			t.Errorf("sessionCommand(%q) = %q, %v; want %q, error %v", c.set, got, err, c.want, c.wantErr)
		}
	}
}

func (w *watched) command(name, id string) (int, string, string) {
	w.t.Helper()
	var stdout, stderr bytes.Buffer
	code := runSessionCommand(name, id, w.home, w.cwd, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func (w *watched) show() map[string]any {
	w.t.Helper()
	code, stdout, stderr := w.command("show-session", "old1")
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != exitOK {
		w.t.Fatalf("show: code %d, %v, stdout %q, stderr %q", code, err, stdout, stderr)
	}
	return out
}

func TestListSessions(t *testing.T) {
	w := watchSession(t, "", session.SessionEnd{Reason: "exit"})
	list := func() map[string]any {
		t.Helper()
		code, stdout, stderr := w.command("list-sessions", "")
		var line map[string]any
		if err := json.Unmarshal([]byte(stdout), &line); err != nil || code != exitOK || strings.Count(stdout, "\n") != 1 {
			t.Fatalf("list: code %d, %v, stdout %q, stderr %q; want one line", code, err, stdout, stderr)
		}
		return line
	}

	line := list()
	keys := []string{"cwd", "id", "lastActive", "live", "parked", "startedAt", "title"}
	if got := slices.Sorted(maps.Keys(line)); !slices.Equal(got, keys) {
		t.Errorf("fields = %v, want %v", got, keys)
	}
	if line["id"] != "old1" || line["cwd"] != w.cwd || line["title"] != "first" || line["live"] != false {
		t.Errorf("line = %v", line)
	}

	w.hold(session.LockBackground)
	if line := list(); line["live"] != true || line["lockMode"] != "background" {
		t.Errorf("line of a live session = %v", line)
	}
}

func TestShowSession_State(t *testing.T) {
	parked := []any{shellCall("t1", "make"), session.Parked{ToolUseID: "t1"}}
	for _, c := range []struct {
		name     string
		mode     session.LockMode
		events   []any
		state    string
		lockMode any
	}{
		{"running", session.LockBackground, nil, "running", "background"},
		{"parked, still locked", session.LockBackground, parked, "parked", "background"},
		{"parked", "", append(parked, session.SessionEnd{Reason: "parked"}), "parked", nil},
		{"finished", "", []any{session.SessionEnd{Reason: "exit"}}, "finished", nil},
		{"lost", "", nil, "lost", nil},
		{"open", session.LockForeground, nil, "open", "foreground"},
		{"open with a parked call", session.LockForeground, parked, "open", "foreground"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := watchSession(t, c.mode, c.events...).show()
			if out["state"] != c.state || out["live"] != (c.mode != "") || out["lockMode"] != c.lockMode {
				t.Errorf("state %v, live %v, lockMode %v; want %s, %v, %v",
					out["state"], out["live"], out["lockMode"], c.state, c.mode != "", c.lockMode)
			}
		})
	}
}

func TestShowSession_Object(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	start := session.SessionStart{ID: "old1", CWD: cwd, StartedAt: time.Now().UTC()}
	w := &watched{t: t, runWatch: newRunWatch(home, cwd, session.SessionPath(home, cwd, start.ID, start.StartedAt))}
	w.append(w.path, start)

	out := w.show()
	keys := []string{"cwd", "id", "live", "messages", "model", "state", "subagents", "usage"}
	if got := slices.Sorted(maps.Keys(out)); !slices.Equal(got, keys) {
		t.Errorf("fields = %v, want %v", got, keys)
	}
	for _, key := range []string{"messages", "subagents"} {
		if list, ok := out[key].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %#v, want []", key, out[key])
		}
	}
}

func TestShowSession_Messages(t *testing.T) {
	thought := []common.Block{
		{Kind: common.BlockThinking, Text: "hm", Signature: "SECRET-SIGNATURE"},
		{Kind: common.BlockRedactedThinking, Data: "SECRET-DATA"},
		{Kind: common.BlockText, Text: "reply"},
	}
	call := subagentCall("s1")
	call.Content = append(slices.Clone(thought), call.Content...)
	call.Usage = &common.Usage{InputTokens: 12, OutputTokens: 3}
	skillText := []common.Block{
		{Kind: common.BlockText, Text: "/tidy now"},
		{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, "tidy", "SKILL-BODY")},
		{Kind: common.BlockText, Text: skills.MarkBlock(skills.ReattachMarker, "lint", "SKILL-BODY")},
	}
	w := watchSession(t, "", session.ModelChange{Model: "m-1", ModelConfig: "main"},
		session.UserMessage{Content: skillText}, call)
	w.child(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "task"}}}, session.AssistantMessage{Content: thought})
	before := readText(t, w.path)

	code, stdout, stderr := w.command("show-session", "old1")
	if code != exitOK {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	for _, hidden := range []string{"SECRET", "SKILL-BODY", "redacted_thinking", "signature"} {
		if strings.Contains(stdout, hidden) {
			t.Errorf("the output holds %q: %s", hidden, stdout)
		}
	}
	var out struct {
		ID, CWD, Model string
		Usage          common.Usage
		Messages       []common.Message
		Subagents      []struct {
			ID               string
			ParentToolUseIDs []string
			Messages         []common.Message
		}
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "old1" || out.CWD != w.cwd || out.Model != "main" || out.Usage != *call.Usage {
		t.Errorf("id %q, cwd %q, model %q, usage %+v", out.ID, out.CWD, out.Model, out.Usage)
	}
	want := []common.Block{
		{Kind: common.BlockText, Text: "/tidy now"},
		{Kind: "skill", Text: "tidy"},
		{Kind: "skill", Text: "lint"},
	}
	if got := out.Messages[1].Content; !equalJSON(got, want) {
		t.Errorf("skill message = %+v, want %+v", got, want)
	}
	cleaned := []common.Block{{Kind: common.BlockThinking, Text: "hm"}, {Kind: common.BlockText, Text: "reply"}}
	if got := out.Messages[2].Content[:2]; !equalJSON(got, cleaned) {
		t.Errorf("assistant message = %+v, want %+v first", got, cleaned)
	}
	if len(out.Subagents) != 1 || out.Subagents[0].ID != "old1-sub-1" ||
		!slices.Equal(out.Subagents[0].ParentToolUseIDs, []string{"s1"}) ||
		!equalJSON(out.Subagents[0].Messages[1].Content, cleaned) {
		t.Errorf("subagents = %+v", out.Subagents)
	}
	if readText(t, w.path) != before {
		t.Error("the session file changed")
	}
}

func equalJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

func TestSessionCommand_UnknownSession(t *testing.T) {
	w := watchSession(t, "")
	w.child()
	for _, name := range []string{"show-session", "stop-session", "delete-session"} {
		for _, id := range []string{"nope", "old1-sub-1", ""} {
			code, stdout, stderr := w.command(name, id)
			if code != exitError || stdout != "" || !strings.Contains(stderr, "no session") {
				t.Errorf("--%s %q: code %d, stdout %q, stderr %q", name, id, code, stdout, stderr)
			}
		}
	}
}

func TestStopSession_NoSignal(t *testing.T) {
	for _, c := range []struct {
		mode session.LockMode
		code int
		want string
	}{
		{"", exitOK, "not running"},
		{session.LockForeground, exitError, "open in another gohome process"},
	} {
		w := watchSession(t, c.mode)
		code, stdout, stderr := w.command("stop-session", "old1")
		if code != c.code || stdout != "" || !strings.Contains(stderr, c.want) {
			t.Errorf("lock %q: code %d, stdout %q, stderr %q; want %d and %q", c.mode, code, stdout, stderr, c.code, c.want)
		}
	}
}

func TestDeleteSession(t *testing.T) {
	for _, mode := range []session.LockMode{session.LockForeground, session.LockBackground} {
		w := watchSession(t, mode)
		code, stdout, stderr := w.command("delete-session", "old1")
		if code != exitError || stdout != "" || !strings.Contains(stderr, "open in another gohome process") {
			t.Errorf("lock %q: code %d, stdout %q, stderr %q", mode, code, stdout, stderr)
		}
		sessiontest.CheckLive(t, w.path, true)
		if _, err := os.Stat(w.path); err != nil {
			t.Errorf("a session in use was deleted: %v", err)
		}
	}

	w := watchSession(t, "")
	code, stdout, stderr := w.command("delete-session", "old1")
	if code != exitOK || stdout != "" || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q; want silence", code, stdout, stderr)
	}
	if _, err := os.Stat(w.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the session file is still there (err %v)", err)
	}
}

func TestShowSession_SubagentLeftOut(t *testing.T) {
	for _, mode := range []session.LockMode{"", session.LockBackground} {
		w := watchSession(t, mode)
		w.child(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "task"}}})
		broken := session.SessionPath(w.home, w.cwd, "old1-sub-2", time.Now().UTC())
		if err := os.WriteFile(broken, []byte("{broken\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := w.command("show-session", "old1")
		var out struct {
			Subagents []struct{ ID string }
			Warnings  []string
		}
		if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != exitOK {
			t.Fatalf("lock %q: code %d, %v, stdout %q, stderr %q", mode, code, err, stdout, stderr)
		}
		if len(out.Subagents) != 1 || out.Subagents[0].ID != "old1-sub-1" {
			t.Errorf("lock %q: subagents = %v, want old1-sub-1", mode, out.Subagents)
		}
		if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "old1-sub-2") || stderr != "gohome: "+out.Warnings[0]+"\n" {
			t.Errorf("lock %q: warnings = %q, stderr %q; want old1-sub-2 in both", mode, out.Warnings, stderr)
		}
	}
}
