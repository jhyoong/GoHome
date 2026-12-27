package guard

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type fakeFrontend struct {
	called   bool
	lastReq  ApprovalRequest
	response ApprovalDecision
	err      error
}

func (f *fakeFrontend) RequestApproval(_ context.Context, req ApprovalRequest) (ApprovalDecision, error) {
	f.called = true
	f.lastReq = req
	return f.response, f.err
}

func newTestGuard(wl *Whitelist, fe Frontend) *Guard {
	return NewGuard(wl, fe, nil)
}

func emptyWhitelist(t *testing.T) *Whitelist {
	t.Helper()
	wl := Compile(WhitelistFile{}, WhitelistFile{}, "")
	return wl
}

func whitelistWith(t *testing.T, tools []string, shell []string) *Whitelist {
	t.Helper()
	wl := Compile(WhitelistFile{Tools: tools, Shell: shell}, WhitelistFile{}, "")
	return wl
}

func shellInput(cmd string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return b
}

func TestCheck_ParkedPassesThrough(t *testing.T) {
	withGOOS(t, "linux")
	for name, tc := range map[string]struct {
		cmd  string
		yolo bool
	}{
		"approval":      {"rm x", false},
		"sudo password": {"sudo ls", true},
	} {
		t.Run(name, func(t *testing.T) {
			fe := &fakeFrontend{err: tools.ErrParked}
			g := newTestGuard(emptyWhitelist(t), fe)
			g.SetYolo(tc.yolo)
			dec, err := g.Check(context.Background(), "s", "shell", shellInput(tc.cmd))
			if !errors.Is(err, tools.ErrParked) || dec.Allow || !fe.called {
				t.Errorf("Check = %+v, %v, want ErrParked", dec, err)
			}
		})
	}
}

func TestCheck_Yolo_NoFrontendCall(t *testing.T) {
	fe := &fakeFrontend{}
	g := newTestGuard(emptyWhitelist(t), fe)
	g.SetYolo(true)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("yolo: expected Allow=true")
	}
	if dec.Reason != "yolo" {
		t.Errorf("yolo: expected reason 'yolo', got %q", dec.Reason)
	}
	if fe.called {
		t.Error("yolo: frontend should not be called")
	}
}

func TestCheck_Whitelisted_NoFrontendCall(t *testing.T) {
	fe := &fakeFrontend{}
	wl := whitelistWith(t, []string{"read"}, nil)
	g := newTestGuard(wl, fe)

	dec, err := g.Check(context.Background(), "sess1", "read", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("whitelisted: expected Allow=true")
	}
	if dec.Reason != "whitelisted" {
		t.Errorf("whitelisted: expected reason 'whitelisted', got %q", dec.Reason)
	}
	if fe.called {
		t.Error("whitelisted: frontend should not be called")
	}
}

func TestCheck_AllowOnce(t *testing.T) {
	fe := &fakeFrontend{
		response: ApprovalDecision{Outcome: AllowOnce},
	}
	g := newTestGuard(emptyWhitelist(t), fe)

	dec, err := g.Check(context.Background(), "sess1", "write", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("allow_once: expected Allow=true")
	}
	if dec.Reason != "user_once" {
		t.Errorf("allow_once: expected reason 'user_once', got %q", dec.Reason)
	}
	if !fe.called {
		t.Error("allow_once: frontend should have been called")
	}
}

func TestCheck_AllowAlways(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	fe := &fakefrontend_allowAlways{
		decision: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "^git status"},
	}
	g := NewGuard(wl, fe, nil)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("git status"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("allow_always: expected Allow=true")
	}
	if dec.Reason != "user_always" {
		t.Errorf("allow_always: expected reason 'user_always', got %q", dec.Reason)
	}

	fe2 := &fakeFrontend{}
	g2 := NewGuard(wl, fe2, nil)
	dec2, err := g2.Check(context.Background(), "sess1", "shell", shellInput("git status"))
	if err != nil {
		t.Fatalf("unexpected error on second call: %v", err)
	}
	if !dec2.Allow {
		t.Error("allow_always second call: expected Allow=true")
	}
	if fe2.called {
		t.Error("allow_always second call: frontend should not be called (pattern persisted)")
	}
}

type fakefrontend_allowAlways struct {
	called   bool
	decision ApprovalDecision
}

func (f *fakefrontend_allowAlways) RequestApproval(_ context.Context, req ApprovalRequest) (ApprovalDecision, error) {
	f.called = true
	return f.decision, nil
}

func TestCheck_AllowAlways_SavedPattern(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	const wantPattern = "^git log"
	fe := &fakefrontend_allowAlways{
		decision: ApprovalDecision{Outcome: AllowAlways, SavedPattern: wantPattern},
	}
	g := NewGuard(wl, fe, nil)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("git log"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("allow_always: expected Allow=true")
	}
	if dec.Reason != "user_always" {
		t.Errorf("allow_always: expected reason 'user_always', got %q", dec.Reason)
	}
	if dec.SavedPattern != wantPattern {
		t.Errorf("allow_always: Decision.SavedPattern = %q, want %q", dec.SavedPattern, wantPattern)
	}
}

func TestCheck_Deny(t *testing.T) {
	fe := &fakeFrontend{
		response: ApprovalDecision{Outcome: Deny},
	}
	g := newTestGuard(emptyWhitelist(t), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow {
		t.Error("deny: expected Allow=false")
	}
	if dec.Reason != "user_denied" {
		t.Errorf("deny: expected reason 'user_denied', got %q", dec.Reason)
	}
}

func TestCheck_DenySteer(t *testing.T) {
	fe := &fakeFrontend{
		response: ApprovalDecision{
			Outcome:      DenySteer,
			SteerMessage: "please use a safer command",
		},
	}
	g := newTestGuard(emptyWhitelist(t), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow {
		t.Error("deny_steer: expected Allow=false")
	}
	if dec.Reason != "user_denied_steer" {
		t.Errorf("deny_steer: expected reason 'user_denied_steer', got %q", dec.Reason)
	}
	if dec.SteerMessage != "please use a safer command" {
		t.Errorf("deny_steer: expected steer message, got %q", dec.SteerMessage)
	}
}

func TestCheck_SudoCommand_NeedsPasswordAndThreadsIt(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{
		response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "secret123"},
	}
	g := newTestGuard(emptyWhitelist(t), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt install vim"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fe.lastReq.NeedsSudoPassword {
		t.Error("expected NeedsSudoPassword=true for sudo command")
	}
	if dec.SudoPassword != "secret123" {
		t.Errorf("SudoPassword = %q, want %q", dec.SudoPassword, "secret123")
	}
}

func TestCheck_PlainCallGetsNoPassword(t *testing.T) {
	withGOOS(t, "linux")
	for _, outcome := range []ApprovalOutcome{AllowOnce, AllowAlways} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: outcome, SavedPattern: "^ls", SudoPassword: "secret123"}}
		dec, err := newTestGuard(emptyWhitelist(t), fe).Check(context.Background(), "sess1", "shell", shellInput("ls -la"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !dec.Allow || dec.SudoPassword != "" {
			t.Errorf("outcome %v: got %+v, want it allowed without a password", outcome, dec)
		}
	}
}

func TestCheck_NonSudoCommand_DoesNotSetNeedsSudoPassword(t *testing.T) {
	fe := &fakeFrontend{
		response: ApprovalDecision{Outcome: AllowOnce},
	}
	g := newTestGuard(emptyWhitelist(t), fe)

	_, _ = g.Check(context.Background(), "sess1", "shell", shellInput("ls -la"))
	if fe.lastReq.NeedsSudoPassword {
		t.Error("expected NeedsSudoPassword=false for non-sudo command")
	}
}

func TestCheck_Denylist_BlocksBeforeYolo(t *testing.T) {
	fe := &fakeFrontend{}
	dl := CompileDenylist([]string{"rm -rf /"})
	wl := emptyWhitelist(t)
	g := NewGuard(wl, fe, dl)
	g.SetYolo(true)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow {
		t.Error("denylist: expected Allow=false even in yolo mode")
	}
	if dec.Reason != "denylisted" {
		t.Errorf("denylist: expected reason 'denylisted', got %q", dec.Reason)
	}
	if dec.DenyInfo == "" {
		t.Error("denylist: expected DenyInfo to be set")
	}
	if fe.called {
		t.Error("denylist: frontend should not be called")
	}
}

func TestCheck_Denylist_BlocksBeforeWhitelist(t *testing.T) {
	fe := &fakeFrontend{}
	dl := CompileDenylist([]string{"rm -rf /"})
	wl := whitelistWith(t, nil, []string{"^rm"})
	g := NewGuard(wl, fe, dl)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow {
		t.Error("denylist: expected Allow=false even when whitelisted")
	}
	if dec.Reason != "denylisted" {
		t.Errorf("denylist: expected reason 'denylisted', got %q", dec.Reason)
	}
}

func TestCheck_Denylist_NonMatchingCommand_PassesThrough(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	dl := CompileDenylist([]string{"rm -rf /"})
	wl := emptyWhitelist(t)
	g := NewGuard(wl, fe, dl)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("ls -la"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("expected non-matching command to pass through")
	}
}

func TestCheck_Denylist_NonShellTool_NotChecked(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	dl := CompileDenylist([]string{"rm -rf /"})
	wl := emptyWhitelist(t)
	g := NewGuard(wl, fe, dl)

	dec, err := g.Check(context.Background(), "sess1", "write", json.RawMessage(`{"path":"rm -rf /"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("expected non-shell tool to pass through denylist")
	}
}

func TestCheck_Denylist_Nil_NoEffect(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	wl := emptyWhitelist(t)
	g := NewGuard(wl, fe, nil)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow {
		t.Error("expected nil denylist to have no effect")
	}
}

func TestCheck_WhitelistedSudo_AsksPasswordOnly(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "pw"}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fe.called {
		t.Fatal("whitelisted sudo: frontend should be called for the password")
	}
	req := fe.lastReq
	if !req.NeedsSudoPassword || !req.PasswordOnly {
		t.Errorf("request flags: NeedsSudoPassword=%v PasswordOnly=%v, want both true",
			req.NeedsSudoPassword, req.PasswordOnly)
	}
	if req.SessionID != "sess1" || req.Tool != "shell" || req.Summary != "sudo apt update" {
		t.Errorf("request fields: %+v", req)
	}
	if !dec.Allow || dec.Reason != "whitelisted" || dec.SudoPassword != "pw" {
		t.Errorf("decision: got %+v, want Allow whitelisted with pw", dec)
	}
}

func TestCheck_WhitelistedSudo_DenySteer(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: DenySteer, SteerMessage: "use brew"}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || dec.Reason != "user_denied_steer" || dec.SteerMessage != "use brew" {
		t.Errorf("decision = %+v, want a deny with the message", dec)
	}
}

func TestCheck_WhitelistedSudo_DenyBlocks(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow || dec.Reason != "user_denied" {
		t.Errorf("decision: got %+v, want blocked user_denied", dec)
	}
}

func TestCheck_WhitelistedSudo_FrontendError(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{err: context.Canceled}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)

	if _, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update")); err == nil {
		t.Error("expected frontend error to propagate")
	}
}

func TestCheck_WhitelistedShellNonSudo_NoFrontendCall(t *testing.T) {
	fe := &fakeFrontend{}
	g := newTestGuard(whitelistWith(t, nil, []string{"^ls"}), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("ls -la"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow || dec.Reason != "whitelisted" {
		t.Errorf("decision: got %+v, want Allow whitelisted", dec)
	}
	if fe.called {
		t.Error("whitelisted non-sudo shell: frontend should not be called")
	}
}

func TestCheck_YoloSudo_AsksPasswordOnly(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "pw"}}
	g := newTestGuard(emptyWhitelist(t), fe)
	g.SetYolo(true)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo ls"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fe.called || !fe.lastReq.PasswordOnly || !fe.lastReq.NeedsSudoPassword {
		t.Fatalf("yolo sudo: want password-only request, called=%v req=%+v", fe.called, fe.lastReq)
	}
	if !dec.Allow || dec.Reason != "yolo" || dec.SudoPassword != "pw" {
		t.Errorf("decision: got %+v, want Allow yolo with pw", dec)
	}
}

func TestCheck_YoloSudo_DenyBlocks(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := newTestGuard(emptyWhitelist(t), fe)
	g.SetYolo(true)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo ls"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Allow {
		t.Errorf("decision: got %+v, want deny", dec)
	}
}

func TestCheck_WhitelistedSudo_AllowAlwaysAddsNothing(t *testing.T) {
	withGOOS(t, "linux")
	projPath := t.TempDir() + "/whitelist.json"
	wl := Compile(WhitelistFile{Shell: []string{"^sudo apt"}}, WhitelistFile{}, projPath)
	fe := &fakeFrontend{response: ApprovalDecision{
		Outcome: AllowAlways, SavedPattern: "^sudo apt", SudoPassword: "pw",
	}}
	g := NewGuard(wl, fe, nil)

	dec, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.Allow || dec.Reason != "whitelisted" || dec.SavedPattern != "" || dec.SudoPassword != "pw" {
		t.Errorf("decision: got %+v, want Allow whitelisted, no pattern, pw", dec)
	}
	if _, err := os.Stat(projPath); !os.IsNotExist(err) {
		t.Errorf("project whitelist should not be written, stat err: %v", err)
	}
}

func TestCheck_WhitelistedSudo_NoSuggestedPattern(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "pw"}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)

	if _, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fe.lastReq.SuggestedPattern != "" {
		t.Errorf("SuggestedPattern: got %q, want empty", fe.lastReq.SuggestedPattern)
	}
}

func TestCheck_ChainedSudoAfterWhitelisted_FullPrompt(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^git status"}), fe)

	dec, err := g.Check(context.Background(), "sess1", "shell",
		shellInput("git status; sudo chown nobody /etc/passwd"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fe.called {
		t.Fatal("chained command must reach the approval prompt")
	}
	if fe.lastReq.PasswordOnly {
		t.Error("chained command must not get the password-only prompt")
	}
	if dec.Allow {
		t.Errorf("decision: got %+v, want deny", dec)
	}
}

func withGOOS(t *testing.T, goos string) {
	t.Helper()
	old := hostGOOS
	hostGOOS = goos
	t.Cleanup(func() { hostGOOS = old })
}

func TestCheck_SudoOnWindows_NoPasswordPrompt(t *testing.T) {
	withGOOS(t, "windows")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	g := newTestGuard(emptyWhitelist(t), fe)

	_, _ = g.Check(context.Background(), "sess1", "shell", shellInput("sudo ls"))
	if fe.lastReq.NeedsSudoPassword {
		t.Error("NeedsSudoPassword must be false on Windows")
	}

	fe2 := &fakeFrontend{}
	g2 := newTestGuard(whitelistWith(t, nil, []string{"^sudo ls"}), fe2)
	if _, err := g2.Check(context.Background(), "sess1", "shell", shellInput("sudo ls")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fe2.called {
		t.Error("whitelisted sudo on Windows must not ask for a password")
	}
}

func TestSummaryFor_WebTools(t *testing.T) {
	tests := []struct {
		tool, input, want string
	}{
		{"web_search", `{"query":"go generics"}`, "go generics"},
		{"web_fetch", `{"url":"https://go.dev"}`, "https://go.dev"},
		{"web_search", `{bad`, "web_search"},
		{"web_fetch", `{bad`, "web_fetch"},
	}
	for _, tt := range tests {
		if got := summaryFor(tt.tool, json.RawMessage(tt.input)); got != tt.want {
			t.Errorf("summaryFor(%q, %q) = %q, want %q", tt.tool, tt.input, got, tt.want)
		}
	}
}

func TestCheckDenyContinue(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: DenyContinue}}
	g := newTestGuard(emptyWhitelist(t), fe)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("ls"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || dec.Reason != "user_denied_continue" || dec.DenyInfo != DenyContinueMsg || dec.Refused {
		t.Errorf("unexpected decision: %+v", dec)
	}
}

func TestCheckRefuse(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Refuse, Message: "nope"}}
	g := newTestGuard(emptyWhitelist(t), fe)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("ls"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || dec.Reason != "policy_refused" || dec.DenyInfo != "nope" || !dec.Refused {
		t.Errorf("unexpected decision: %+v", dec)
	}
}

func TestCheckDenylistIsRefused(t *testing.T) {
	dl := CompileDenylist([]string{"rm -rf /"})
	g := NewGuard(emptyWhitelist(t), &fakeFrontend{}, dl)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Refused || dec.Reason != "denylisted" {
		t.Errorf("unexpected decision: %+v", dec)
	}
}

func TestCheckSudoPasswordOnlyRefuse(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Refuse, Message: "no sudo"}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || !dec.Refused || dec.DenyInfo != "no sudo" {
		t.Errorf("unexpected decision: %+v", dec)
	}
}

func TestCheckSetsSummaryAndToolUseID(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	g := newTestGuard(emptyWhitelist(t), fe)
	ctx := tools.WithToolUseID(context.Background(), "tu1")
	dec, err := g.Check(ctx, "s", "shell", shellInput("ls -la"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Summary != "ls -la" {
		t.Errorf("Summary = %q", dec.Summary)
	}
	if fe.lastReq.ToolUseID != "tu1" {
		t.Errorf("ToolUseID = %q", fe.lastReq.ToolUseID)
	}
}

func TestCheck_AllowAlways_RefusedPatternNotClaimedSaved(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "^bash"}}
	g := newTestGuard(emptyWhitelist(t), fe)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("bash -c id"))
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Allow || dec.Reason != "user_once" || dec.SavedPattern != "" {
		t.Errorf("got %+v", dec)
	}
}

func TestCheckSudoPasswordOnlyDenyContinue(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: DenyContinue}}
	g := newTestGuard(whitelistWith(t, nil, []string{"^sudo apt"}), fe)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("sudo apt install x"))
	if err != nil {
		t.Fatal(err)
	}
	if !fe.lastReq.PasswordOnly {
		t.Fatal("want a password-only request")
	}
	if dec.Allow || dec.Reason != "user_denied_continue" || dec.DenyInfo != DenyContinueMsg || dec.Refused || dec.Summary != "sudo apt install x" {
		t.Errorf("unexpected decision: %+v", dec)
	}
}

func TestCheck_Summary(t *testing.T) {
	tests := []struct {
		tool  string
		input json.RawMessage
		want  string
	}{
		{"shell", shellInput("git status"), "git status"},
		{"write", json.RawMessage(`{}`), "write"},
		{"read", json.RawMessage(`{"path":"a/b.txt"}`), "a/b.txt"},
		{"write", json.RawMessage(`{"path":"a/b.txt"}`), "a/b.txt"},
		{"edit", json.RawMessage(`{"path":"a/b.txt"}`), "a/b.txt"},
		{"subagent", json.RawMessage(`{"task":"fix it"}`), "fix it"},
	}
	for _, tt := range tests {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
		g := newTestGuard(emptyWhitelist(t), fe)
		dec, _ := g.Check(context.Background(), "sess1", tt.tool, tt.input)
		if dec.Summary != tt.want {
			t.Errorf("%s %s decision summary: got %q, want %q", tt.tool, tt.input, dec.Summary, tt.want)
		}
		if fe.lastReq.Summary != tt.want {
			t.Errorf("%s %s request summary: got %q, want %q", tt.tool, tt.input, fe.lastReq.Summary, tt.want)
		}
	}
}

func TestCheck_DenyInfoNamesOnlyUserPatterns(t *testing.T) {
	dl := CompileDenylist(append([]string{"danger now", `regex:^boom\b`}, DefaultDenyPatterns...))
	const builtIn = "command denied by the built-in denylist"
	for cmd, want := range map[string]string{
		"rm -rf /":          builtIn,
		"mkfs /dev/x":       builtIn,
		":(){ :|:& };:":     builtIn,
		"echo x > /dev/sda": builtIn,
		"danger now":        "command denied by denylist: matched pattern 'danger now'",
		"boom":              `command denied by denylist: matched pattern 'regex:^boom\b'`,
	} {
		dec, err := NewGuard(whitelistWith(t, nil, nil), &fakeFrontend{}, dl).Check(context.Background(), "s", "shell", shellInput(cmd))
		if err != nil {
			t.Fatal(err)
		}
		if dec.DenyInfo != want || !dec.Refused {
			t.Errorf("%q: DenyInfo = %q, Refused = %v, want %q", cmd, dec.DenyInfo, dec.Refused, want)
		}
	}
}
