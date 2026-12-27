package headless

import (
	"bytes"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func sudoResult(id, content string) agent.Event {
	return agent.Event{Kind: agent.EventToolResult, ToolCallID: id, Result: &agent.ToolResult{ToolUseID: id, Content: content}}
}

func sudoReq(id string, passwordOnly bool) guard.ApprovalRequest {
	return guard.ApprovalRequest{Tool: "shell", ToolUseID: id, NeedsSudoPassword: true, PasswordOnly: passwordOnly}
}

func TestSudoPassword_DropRejected(t *testing.T) {
	const rejected = "[exit code 1]\nSorry, try again.\n" + tools.SudoPreauthFailedMarker + "\n"
	for _, c := range []struct {
		name string
		req  guard.ApprovalRequest
		ev   agent.Event
		want string
	}{
		{"rejected", sudoReq("t1", false), sudoResult("t1", rejected), ""},
		{"accepted", sudoReq("t1", false), sudoResult("t1", "[exit code 0]\n"), "pw"},
		{"output of a log file", sudoReq("t1", false), sudoResult("t1", "sudo: 3 incorrect password attempts\nSorry, try again."), "pw"},
		{"another call", sudoReq("t1", false), sudoResult("t2", rejected), "pw"},
		{"a call without sudo", guard.ApprovalRequest{Tool: "read", ToolUseID: "t1"}, sudoResult("t1", rejected), "pw"},
		{"another event", sudoReq("t1", false), agent.Event{Kind: agent.EventToolStarted, ToolCallID: "t1"}, "pw"},
	} {
		s := NewSudoPassword("pw")
		if got := s.For(c.req); got != "pw" {
			t.Fatalf("%s: password = %q before the result, want pw", c.name, got)
		}
		s.DropRejected(c.ev)
		if got := s.For(guard.ApprovalRequest{}); got != c.want {
			t.Errorf("%s: password = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRejectedSudoPassword_PolicyRefusesNextCalls(t *testing.T) {
	for _, p := range []Policy{PolicyDeny, PolicyAuto, PolicyYolo} {
		fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: p, SudoPassword: "wrong"})
		if dec := mustApprove(t, fe, sudoReq("t1", true)); dec.SudoPassword != "wrong" {
			t.Errorf("%s: first call = %+v, want it allowed with the password", p, dec)
		}
		fe.Emit("main", sudoResult("t1", tools.SudoPreauthFailedMarker))
		wantRefuse(t, mustApprove(t, fe, sudoReq("t2", true)), sudoText)
	}
}

func TestRejectedSudoPassword_AskUsesTheCallers(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"approval_response","id":"t2","decision":"allow","sudo_password":"right"}`+"\n", &out, Options{SudoPassword: "wrong"})
	if dec := mustApprove(t, fe, sudoReq("t1", true)); dec.SudoPassword != "wrong" {
		t.Errorf("first call = %+v, want it allowed with the known password", dec)
	}
	fe.Emit("main", sudoResult("t1", tools.SudoPreauthFailedMarker))
	out.Reset()
	if dec := mustApprove(t, fe, sudoReq("t2", true)); dec.SudoPassword != "right" {
		t.Errorf("next call = %+v, want the password of the caller", dec)
	}
	if lines := outputLines(t, &out); len(lines) != 1 || lines[0]["needs_sudo_password"] != true {
		t.Errorf("request = %v, want needs_sudo_password true", lines)
	}
}
