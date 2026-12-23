package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const (
	sudoText   = "Refused: sudo needs a password. Set GOHOME_SUDO_PASSWORD for headless runs."
	configText = "Refused: writes to gohome config files need a user decision, and this headless run cannot ask. Try a different approach."
)

func policyText(p string) string {
	return "Refused: this call is not allowed by the headless approval policy (" + p + "). Try a different approach that does not need it."
}

func plainReq() guard.ApprovalRequest {
	return guard.ApprovalRequest{
		SessionID: "s1",
		ToolUseID: "tu1",
		Tool:      "shell",
		Summary:   "rm -rf build",
		Input:     json.RawMessage(`{"command":"rm -rf build"}`),
	}
}

func mustApprove(t *testing.T, fe *Frontend, req guard.ApprovalRequest) guard.ApprovalDecision {
	t.Helper()
	dec, err := fe.RequestApproval(context.Background(), req)
	if err != nil {
		t.Fatalf("RequestApproval error: %v", err)
	}
	return dec
}

func wantRefuse(t *testing.T, dec guard.ApprovalDecision, msg string) {
	t.Helper()
	if dec.Outcome != guard.Refuse {
		t.Fatalf("outcome = %v, want Refuse", dec.Outcome)
	}
	if dec.Message != msg {
		t.Errorf("message = %q, want %q", dec.Message, msg)
	}
}

func TestParsePolicy(t *testing.T) {
	for _, s := range []string{"deny", "auto", "ask", "yolo"} {
		p, err := ParsePolicy(s)
		if err != nil {
			t.Errorf("ParsePolicy(%q) error: %v", s, err)
		}
		if string(p) != s {
			t.Errorf("ParsePolicy(%q) = %q", s, p)
		}
	}
	for _, s := range []string{"", "bogus"} {
		if _, err := ParsePolicy(s); err == nil {
			t.Errorf("ParsePolicy(%q) want error", s)
		}
	}
}

func TestPolicy_DenyRefuses(t *testing.T) {
	fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: PolicyDeny})
	wantRefuse(t, mustApprove(t, fe, plainReq()), policyText("deny"))
}

func TestPolicy_AutoRefusesWithReason(t *testing.T) {
	fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: PolicyAuto})
	req := plainReq()
	req.AutoReason = "deletes files"
	wantRefuse(t, mustApprove(t, fe, req),
		"Refused: this call is not allowed by the headless approval policy (auto): deletes files. Try a different approach that does not need it.")
}

func TestPolicy_AutoRefusesWithClassifierError(t *testing.T) {
	fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: PolicyAuto})
	req := plainReq()
	req.AutoError = "no answer from m within 30s; raise autoMode.timeoutMs"
	wantRefuse(t, mustApprove(t, fe, req),
		"Refused: this call is not allowed by the headless approval policy (auto): classifier failed: no answer from m within 30s; raise autoMode.timeoutMs. Try a different approach that does not need it.")
}

func TestPolicy_YoloAllows(t *testing.T) {
	fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: PolicyYolo})
	dec := mustApprove(t, fe, plainReq())
	if dec.Outcome != guard.AllowOnce {
		t.Errorf("outcome = %v, want AllowOnce", dec.Outcome)
	}
}

func TestPolicy_PasswordOnly(t *testing.T) {
	for _, p := range []Policy{PolicyDeny, PolicyAuto, PolicyYolo} {
		req := plainReq()
		req.NeedsSudoPassword = true
		req.PasswordOnly = true

		fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: p, SudoPassword: "pw"})
		dec := mustApprove(t, fe, req)
		if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
			t.Errorf("%s with password: got %+v, want AllowOnce with pw", p, dec)
		}

		fe = NewFrontend(false, &bytes.Buffer{}, Options{Policy: p})
		wantRefuse(t, mustApprove(t, fe, req), sudoText)
	}
}

func TestPolicy_ConfigWriteRefused(t *testing.T) {
	for _, p := range []Policy{PolicyDeny, PolicyAuto, PolicyYolo} {
		req := plainReq()
		req.Tool = "write"
		req.ConfigWrite = true
		fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: p})
		wantRefuse(t, mustApprove(t, fe, req), configText)
	}
}

func askFrontend(input string, out *bytes.Buffer, opts Options) *Frontend {
	opts.Policy = PolicyAsk
	return NewInteractiveFrontend(strings.NewReader(input), out, opts)
}

func outputLines(t *testing.T, out *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("output line not JSON: %q", l)
		}
		lines = append(lines, m)
	}
	return lines
}

func countType(lines []map[string]any, typ string) int {
	n := 0
	for _, l := range lines {
		if l["type"] == typ {
			n++
		}
	}
	return n
}

func TestAsk_WritesRequestAndReadsAllow(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"approval_response","id":"tu1","decision":"allow","sudo_password":"x"}`+"\n", &out, Options{})
	req := plainReq()
	req.AutoReason = "r"
	req.AutoError = "e"
	req.Dir = "/p/sub"
	dec := mustApprove(t, fe, req)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "x" {
		t.Errorf("got %+v, want AllowOnce with x", dec)
	}
	lines := outputLines(t, &out)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %s", len(lines), out.String())
	}
	l := lines[0]
	want := map[string]any{
		"type": "approval_request", "id": "tu1", "session_id": "s1", "tool": "shell",
		"summary": "rm -rf build", "needs_sudo_password": false, "password_only": false, "auto_reason": "r",
		"auto_error": "e", "dir": "/p/sub",
	}
	for k, v := range want {
		if l[k] != v {
			t.Errorf("%s = %v, want %v", k, l[k], v)
		}
	}
	in, ok := l["input"].(map[string]any)
	if !ok || in["command"] != "rm -rf build" {
		t.Errorf("input = %v", l["input"])
	}
}

func TestAsk_DenyDecisions(t *testing.T) {
	cases := map[string]guard.ApprovalOutcome{"deny": guard.DenyContinue, "deny_stop": guard.Deny}
	for d, want := range cases {
		var out bytes.Buffer
		fe := askFrontend(`{"type":"approval_response","id":"tu1","decision":"`+d+`"}`+"\n", &out, Options{})
		dec := mustApprove(t, fe, plainReq())
		if dec.Outcome != want {
			t.Errorf("%s: outcome = %v, want %v", d, dec.Outcome, want)
		}
		if fe.RefusedCount() != 0 {
			t.Errorf("%s: RefusedCount = %d, want 0", d, fe.RefusedCount())
		}
	}
}

func TestAsk_UnknownDecisionWarnsAndWaits(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"approval_response","id":"tu1","decision":"maybe"}`+"\n"+
		`{"type":"approval_response","id":"tu1","decision":"deny"}`+"\n", &out, Options{})
	dec := mustApprove(t, fe, plainReq())
	if dec.Outcome != guard.DenyContinue {
		t.Errorf("outcome = %v, want DenyContinue", dec.Outcome)
	}
	if n := countType(outputLines(t, &out), "warning"); n != 1 {
		t.Errorf("warnings = %d, want 1", n)
	}
}

func TestAsk_Interleaving(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"user_message","content":"later"}`+"\n"+
		`{"type":"approval_response","id":"wrong","decision":"allow"}`+"\n"+
		`{"type":"approval_response","id":"tu1","decision":"deny"}`+"\n", &out, Options{})
	dec := mustApprove(t, fe, plainReq())
	if dec.Outcome != guard.DenyContinue {
		t.Errorf("outcome = %v, want DenyContinue", dec.Outcome)
	}
	if n := countType(outputLines(t, &out), "warning"); n != 1 {
		t.Errorf("warnings = %d, want 1", n)
	}
	msg, err := fe.AwaitUserInput(context.Background())
	if err != nil || msg.Text != "later" {
		t.Errorf("AwaitUserInput = %q, %v; want later", msg.Text, err)
	}
}

func TestAsk_ExitWhileWaiting(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"exit"}`+"\n", &out, Options{})
	cancelled := false
	fe.SetCancel(func() { cancelled = true })
	if _, err := fe.RequestApproval(context.Background(), plainReq()); err == nil {
		t.Fatal("want error")
	}
	if !cancelled {
		t.Error("cancel func not called")
	}
	if !fe.ExitRequested() {
		t.Error("ExitRequested = false")
	}
}

func TestAsk_SudoFromEnv(t *testing.T) {
	var out bytes.Buffer
	fe := askFrontend(`{"type":"approval_response","id":"tu1","decision":"allow"}`+"\n", &out, Options{SudoPassword: "envpw"})
	req := plainReq()
	req.NeedsSudoPassword = true
	dec := mustApprove(t, fe, req)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "envpw" {
		t.Errorf("got %+v, want AllowOnce with envpw", dec)
	}
	lines := outputLines(t, &out)
	if len(lines) != 1 || lines[0]["needs_sudo_password"] != false {
		t.Errorf("request = %v, want needs_sudo_password false", lines)
	}
}

func refusedEvent() agent.Event {
	return agent.Event{Kind: agent.EventToolRefused, ToolName: "shell", ToolCallID: "tu1",
		Summary: "rm -rf build", ErrMessage: policyText("deny")}
}

func TestEmit_ToolRefused_Plain(t *testing.T) {
	var out, errOut bytes.Buffer
	fe := NewFrontend(false, &out, Options{Policy: PolicyDeny, Stderr: &errOut})
	fe.Emit("s1", refusedEvent())
	if fe.RefusedCount() != 1 {
		t.Errorf("RefusedCount = %d, want 1", fe.RefusedCount())
	}
	if errOut.String() != "gohome: denied shell: rm -rf build\n" {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestEmit_ToolRefused_Verbose(t *testing.T) {
	var out, errOut bytes.Buffer
	fe := NewFrontend(true, &out, Options{Policy: PolicyDeny, Stderr: &errOut})
	fe.Emit("s1", refusedEvent())
	if fe.RefusedCount() != 1 {
		t.Errorf("RefusedCount = %d, want 1", fe.RefusedCount())
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errOut.String())
	}
	lines := outputLines(t, &out)
	if len(lines) != 1 || lines[0]["kind"] != "tool_refused" {
		t.Errorf("output = %s", out.String())
	}
}

func TestAsk_PasswordOnlyDenyContinues(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("gohome does not detect sudo on Windows")
	}
	var out bytes.Buffer
	fe := askFrontend(`{"type":"approval_response","id":"tu1","decision":"deny"}`+"\n", &out, Options{})
	wl, err := guard.Compile(guard.WhitelistFile{Shell: []string{"^sudo apt"}}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatal(err)
	}
	g := guard.NewGuard(wl, fe, nil)
	ctx := tools.WithToolUseID(context.Background(), "tu1")
	dec, err := g.Check(ctx, "s1", "shell", json.RawMessage(`{"command":"sudo apt install x"}`))
	if err != nil {
		t.Fatal(err)
	}
	lines := outputLines(t, &out)
	if len(lines) != 1 || lines[0]["password_only"] != true {
		t.Fatalf("want one password-only request, got %s", out.String())
	}
	if dec.Allow || dec.Reason != "user_denied_continue" || dec.DenyInfo != guard.DenyContinueMsg {
		t.Errorf("got %+v, want user_denied_continue", dec)
	}
	if fe.RefusedCount() != 0 {
		t.Errorf("RefusedCount = %d, want 0", fe.RefusedCount())
	}
}

func TestEmit_ToolRefused_MultiLineSummaryIsOneLine(t *testing.T) {
	var out, errOut bytes.Buffer
	fe := NewFrontend(false, &out, Options{Policy: PolicyDeny, Stderr: &errOut})
	ev := refusedEvent()
	ev.Summary = "echo a\nrm -rf b\r\nls"
	fe.Emit("s1", ev)
	if want := `gohome: denied shell: echo a\nrm -rf b\r\nls` + "\n"; errOut.String() != want {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
}

func noticeEvent(text string) agent.Event {
	return agent.Event{Kind: agent.EventNotice, Notice: text}
}

func TestEmit_NoticePlainGoesToStderr(t *testing.T) {
	var out, errOut bytes.Buffer
	fe := NewFrontend(false, &out, Options{Stderr: &errOut})
	fe.SetMainSession("s1")
	fe.Emit("s1", noticeEvent("Retrying in 4s (attempt 2): boom"))
	fe.Emit("child", noticeEvent("line one\nline two"))
	want := "gohome: Retrying in 4s (attempt 2): boom\n" +
		"gohome: subagent child: line one\\nline two\n"
	if errOut.String() != want {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
}

func TestEmit_NoticeSilentOrVerbosePrintsNothing(t *testing.T) {
	var out, errOut bytes.Buffer
	// --silent passes no Stderr.
	silent := NewFrontend(false, &out, Options{})
	silent.Emit("s1", noticeEvent("n"))
	silent.Emit("s1", refusedEvent())
	// --verbose writes notices as JSON on stdout instead.
	verbose := NewFrontend(true, &out, Options{Stderr: &errOut})
	verbose.Emit("s1", noticeEvent("n"))
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errOut.String())
	}
}

func TestAsk_QueuedMessageKeepsImages(t *testing.T) {
	img := writeTestPNG(t, t.TempDir())
	var out bytes.Buffer
	fe := askFrontend(`{"type":"user_message","content":"later","images":["`+filepath.ToSlash(img)+`"]}`+"\n"+
		`{"type":"approval_response","id":"tu1","decision":"deny"}`+"\n", &out, Options{})
	mustApprove(t, fe, plainReq())
	msg, err := fe.AwaitUserInput(context.Background())
	if err != nil || msg.Text != "later" || len(msg.Images) != 1 || msg.Images[0].Source() != img {
		t.Errorf("AwaitUserInput = %+v, %v; want later with image %s", msg, err, img)
	}
}

func TestAsk_QueuedBadImageSkipsMessage(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	fe := askFrontend(`{"type":"user_message","content":"later","images":["`+filepath.ToSlash(bad)+`"]}`+"\n"+
		`{"type":"approval_response","id":"tu1","decision":"deny"}`+"\n"+
		`{"type":"user_message","content":"next"}`+"\n", &out, Options{})
	mustApprove(t, fe, plainReq())
	if !strings.Contains(out.String(), "user_message skipped: image") || !strings.Contains(out.String(), "notes.txt") {
		t.Errorf("output = %q, want a skip warning naming the image", out.String())
	}
	msg, err := fe.AwaitUserInput(context.Background())
	if err != nil || msg.Text != "next" {
		t.Errorf("AwaitUserInput = %+v, %v; want next", msg, err)
	}
}

// TestPolicyDecisions checks the decision of every non-ask policy for each
// kind of request, through Decide and through Frontend.RequestApproval. The
// expected values are written out, not taken from the code under test.
func TestPolicyDecisions(t *testing.T) {
	const (
		sudo   = "Refused: sudo needs a password. Set GOHOME_SUDO_PASSWORD for headless runs."
		config = "Refused: writes to gohome config files need a user decision, and this headless run cannot ask. Try a different approach."
		tail   = " Try a different approach that does not need it."
		head   = "Refused: this call is not allowed by the headless approval policy ("
	)
	allow := func(pw string) guard.ApprovalDecision {
		return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: pw}
	}
	no := func(msg string) guard.ApprovalDecision {
		return guard.ApprovalDecision{Outcome: guard.Refuse, Message: msg}
	}
	type want struct{ deny, auto, yolo guard.ApprovalDecision }
	cases := []struct {
		name string
		req  guard.ApprovalRequest
		pw   string
		want want
	}{
		{"plain", guard.ApprovalRequest{Tool: "shell"}, "",
			want{no(head + "deny)." + tail), no(head + "auto)." + tail), allow("")}},
		{"plain with password", guard.ApprovalRequest{Tool: "shell"}, "pw",
			want{no(head + "deny)." + tail), no(head + "auto)." + tail), allow("pw")}},
		{"config write", guard.ApprovalRequest{Tool: "write", ConfigWrite: true}, "pw",
			want{no(config), no(config), no(config)}},
		{"password only, password known", guard.ApprovalRequest{Tool: "shell", NeedsSudoPassword: true, PasswordOnly: true}, "pw",
			want{allow("pw"), allow("pw"), allow("pw")}},
		{"password only, no password", guard.ApprovalRequest{Tool: "shell", NeedsSudoPassword: true, PasswordOnly: true}, "",
			want{no(sudo), no(sudo), no(sudo)}},
		{"needs sudo, password known", guard.ApprovalRequest{Tool: "shell", NeedsSudoPassword: true}, "pw",
			want{no(head + "deny)." + tail), no(head + "auto)." + tail), allow("pw")}},
		{"needs sudo, no password", guard.ApprovalRequest{Tool: "shell", NeedsSudoPassword: true}, "",
			want{no(head + "deny)." + tail), no(head + "auto)." + tail), no(sudo)}},
		{"auto reason", guard.ApprovalRequest{Tool: "shell", AutoReason: "deletes files"}, "",
			want{no(head + "deny)." + tail), no(head + "auto): deletes files." + tail), allow("")}},
		{"auto error", guard.ApprovalRequest{Tool: "shell", AutoError: "timeout"}, "",
			want{no(head + "deny)." + tail), no(head + "auto): classifier failed: timeout." + tail), allow("")}},
	}
	for _, c := range cases {
		for _, pol := range []struct {
			p    Policy
			want guard.ApprovalDecision
		}{{PolicyDeny, c.want.deny}, {PolicyAuto, c.want.auto}, {PolicyYolo, c.want.yolo}} {
			t.Run(c.name+"/"+string(pol.p), func(t *testing.T) {
				if got := Decide(pol.p, c.req, c.pw); got != pol.want {
					t.Errorf("Decide = %+v, want %+v", got, pol.want)
				}
				fe := NewFrontend(false, &bytes.Buffer{}, Options{Policy: pol.p, SudoPassword: c.pw})
				if got := mustApprove(t, fe, c.req); got != pol.want {
					t.Errorf("RequestApproval = %+v, want %+v", got, pol.want)
				}
			})
		}
	}
}

// Decide is not meant for ask, but it must refuse and not allow.
func TestDecide_AskRefuses(t *testing.T) {
	wantRefuse(t, Decide(PolicyAsk, plainReq(), ""), policyText("ask"))
}
