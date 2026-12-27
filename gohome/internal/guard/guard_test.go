package guard

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func whitelistWith(t *testing.T, tools []string, shell []string) *Whitelist {
	t.Helper()
	wl := Compile(WhitelistFile{Tools: tools, Shell: shell}, WhitelistFile{}, "")
	return wl
}

func shellRules(rules ...string) *Whitelist {
	return Compile(WhitelistFile{Shell: rules}, WhitelistFile{}, "")
}

func check(t *testing.T, g *Guard, tool string, input json.RawMessage) Decision {
	t.Helper()
	dec, err := g.Check(context.Background(), "sess1", tool, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return dec
}

func wantAllows(t *testing.T, wl *Whitelist, cases map[string]bool) {
	t.Helper()
	for cmd, want := range cases {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func wantDenied(t *testing.T, dl *Denylist, want bool, cmds ...string) {
	t.Helper()
	for _, cmd := range cmds {
		if got, pattern := dl.Denies("shell", shellInput(cmd)); got != want {
			t.Errorf("Denies(%q) = %v (%q), want %v", cmd, got, pattern, want)
		}
	}
}

func wantSuggested(t *testing.T, cases map[string]string) {
	t.Helper()
	for cmd, want := range cases {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want {
			t.Errorf("Suggest(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func wantNoSuggestion(t *testing.T, cmds ...string) {
	t.Helper()
	for _, cmd := range cmds {
		wantSuggested(t, map[string]string{cmd: ""})
	}
}

type ruleVerdict string

const (
	ruleRefused ruleVerdict = "refused"
	ruleWarned  ruleVerdict = "warned"
	rulePlain   ruleVerdict = "plain"
)

func wantRules(t *testing.T, want ruleVerdict, patterns ...string) {
	t.Helper()
	for _, p := range patterns {
		_, warning, err := ValidatePattern(p)
		got := rulePlain
		if err != nil {
			got = ruleRefused
		} else if warning != "" {
			got = ruleWarned
		}
		if got != want {
			t.Errorf("ValidatePattern(%q) = %q, %v; want %s", p, warning, err, want)
		}
	}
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
			g := newTestGuard(shellRules(), fe)
			g.SetYolo(tc.yolo)
			dec, err := g.Check(context.Background(), "s", "shell", shellInput(tc.cmd))
			if !errors.Is(err, tools.ErrParked) || dec.Allow || !fe.called {
				t.Errorf("Check = %+v, %v, want ErrParked", dec, err)
			}
		})
	}
}

func TestCheck_Decisions(t *testing.T) {
	withGOOS(t, "linux")
	const allowed, sudo = "^ls", "^sudo apt"
	answer := func(o ApprovalOutcome) ApprovalDecision {
		return ApprovalDecision{Outcome: o, SteerMessage: "use brew", Message: "nope", SudoPassword: "pw"}
	}
	denylisted := Decision{Reason: "denylisted", Refused: true, DenyInfo: "command denied by denylist: matched pattern 'rm -rf /'"}
	denied := Decision{Reason: "user_denied"}
	steered := Decision{Reason: "user_denied_steer", SteerMessage: "use brew"}
	continued := Decision{Reason: "user_denied_continue", DenyInfo: DenyContinueMsg}
	refused := Decision{Reason: "policy_refused", DenyInfo: "nope", Refused: true}
	for _, tc := range []struct {
		name   string
		cmd    string
		yolo   bool
		answer ApprovalDecision
		want   Decision
		asked  string
	}{
		{"yolo", "rm -rf x", true, ApprovalDecision{}, Decision{Allow: true, Reason: "yolo"}, ""},
		{"rule", "ls -la", false, ApprovalDecision{}, Decision{Allow: true, Reason: "whitelisted"}, ""},
		{"denylist before yolo", "rm -rf /", true, ApprovalDecision{}, denylisted, ""},
		{"denylist before a rule", "ls rm -rf /", false, ApprovalDecision{}, denylisted, ""},

		{"allow once", "make", false, answer(AllowOnce), Decision{Allow: true, Reason: "user_once"}, "approval"},
		{"deny", "make", false, answer(Deny), denied, "approval"},
		{"deny with a message", "make", false, answer(DenySteer), steered, "approval"},
		{"deny and continue", "make", false, answer(DenyContinue), continued, "approval"},
		{"refuse", "make", false, answer(Refuse), refused, "approval"},
		{"unknown outcome", "make", false, answer("x"), Decision{Reason: "unknown_outcome"}, "approval"},
		{"sudo", "sudo ls", false, answer(AllowOnce), Decision{Allow: true, Reason: "user_once", SudoPassword: "pw"}, "approval+sudo"},
		{"sudo chained to a rule", "ls; sudo apt update", false, answer(Deny), denied, "approval+sudo"},

		{"yolo sudo", "sudo ls", true, answer(AllowOnce), Decision{Allow: true, Reason: "yolo", SudoPassword: "pw"}, "password"},
		{"yolo sudo denied", "sudo ls", true, answer(Deny), denied, "password"},
		{"rule sudo", "sudo apt update", false, answer(AllowOnce), Decision{Allow: true, Reason: "whitelisted", SudoPassword: "pw"}, "password"},
		{"rule sudo denied", "sudo apt update", false, answer(Deny), denied, "password"},
		{"rule sudo, message", "sudo apt update", false, answer(DenySteer), steered, "password"},
		{"rule sudo, continue", "sudo apt update", false, answer(DenyContinue), continued, "password"},
		{"rule sudo refused", "sudo apt update", false, answer(Refuse), refused, "password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fe := &fakeFrontend{response: tc.answer}
			g := NewGuard(shellRules(allowed, sudo), fe, CompileDenylist([]string{"rm -rf /"}))
			g.SetYolo(tc.yolo)
			tc.want.Summary = tc.cmd
			if got := check(t, g, "shell", shellInput(tc.cmd)); got != tc.want {
				t.Errorf("decision = %+v, want %+v", got, tc.want)
			}
			req := ApprovalRequest{}
			if tc.asked != "" {
				req = ApprovalRequest{SessionID: "sess1", Tool: "shell", Input: shellInput(tc.cmd), Summary: tc.cmd,
					NeedsSudoPassword: tc.asked != "approval", PasswordOnly: tc.asked == "password"}
			}
			if strings.HasPrefix(tc.asked, "approval") {
				req.SuggestedPattern, req.PatternWarning = Suggest("shell", req.Input)
			}
			if !reflect.DeepEqual(fe.lastReq, req) {
				t.Errorf("request = %+v, want %+v", fe.lastReq, req)
			}
		})
	}
}

func TestCheck_AllowAlways(t *testing.T) {
	wl := Compile(WhitelistFile{}, WhitelistFile{}, filepath.Join(t.TempDir(), "whitelist.json"))
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "^git log"}}
	g := newTestGuard(wl, fe)
	dec := check(t, g, "shell", shellInput("git log"))
	if !dec.Allow || dec.Reason != "user_always" || dec.SavedPattern != "^git log" || dec.SaveError != nil {
		t.Errorf("decision = %+v, want user_always with the saved rule", dec)
	}
	fe.called = false
	if dec := check(t, g, "shell", shellInput("git log")); !dec.Allow || fe.called {
		t.Errorf("second call: %+v, asked = %v, want it allowed by the rule", dec, fe.called)
	}
}

func TestCheck_Whitelisted_NoFrontendCall(t *testing.T) {
	fe := &fakeFrontend{}
	wl := whitelistWith(t, []string{"read"}, nil)
	g := newTestGuard(wl, fe)

	dec := check(t, g, "read", nil)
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

func TestCheck_PlainCallGetsNoPassword(t *testing.T) {
	withGOOS(t, "linux")
	for _, outcome := range []ApprovalOutcome{AllowOnce, AllowAlways} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: outcome, SavedPattern: "^ls", SudoPassword: "secret123"}}
		dec := check(t, newTestGuard(shellRules(), fe), "shell", shellInput("ls -la"))
		if !dec.Allow || dec.SudoPassword != "" {
			t.Errorf("outcome %v: got %+v, want it allowed without a password", outcome, dec)
		}
	}
}

func TestCheck_Denylist_NonShellTool_NotChecked(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	dl := CompileDenylist([]string{"rm -rf /"})
	wl := shellRules()
	g := NewGuard(wl, fe, dl)

	dec := check(t, g, "write", json.RawMessage(`{"path":"rm -rf /"}`))
	if !dec.Allow {
		t.Error("expected non-shell tool to pass through denylist")
	}
}

func TestCheck_WhitelistedSudo_FrontendError(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{err: context.Canceled}
	g := newTestGuard(shellRules("^sudo apt"), fe)

	if _, err := g.Check(context.Background(), "sess1", "shell", shellInput("sudo apt update")); err == nil {
		t.Error("expected frontend error to propagate")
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

	dec := check(t, g, "shell", shellInput("sudo apt update"))
	if !dec.Allow || dec.Reason != "whitelisted" || dec.SavedPattern != "" || dec.SudoPassword != "pw" {
		t.Errorf("decision: got %+v, want Allow whitelisted, no pattern, pw", dec)
	}
	if _, err := os.Stat(projPath); !os.IsNotExist(err) {
		t.Errorf("project whitelist should not be written, stat err: %v", err)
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
	g := newTestGuard(shellRules(), fe)

	check(t, g, "shell", shellInput("sudo ls"))
	if fe.lastReq.NeedsSudoPassword {
		t.Error("NeedsSudoPassword must be false on Windows")
	}

	fe2 := &fakeFrontend{}
	g2 := newTestGuard(shellRules("^sudo ls"), fe2)
	check(t, g2, "shell", shellInput("sudo ls"))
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

func TestCheckSetsSummaryAndToolUseID(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	g := newTestGuard(shellRules(), fe)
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
	g := newTestGuard(shellRules(), fe)
	dec := check(t, g, "shell", shellInput("bash -c id"))
	if !dec.Allow || dec.Reason != "user_once" || dec.SavedPattern != "" {
		t.Errorf("got %+v", dec)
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
		g := newTestGuard(shellRules(), fe)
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
		dec := check(t, NewGuard(shellRules(), &fakeFrontend{}, dl), "shell", shellInput(cmd))
		if dec.DenyInfo != want || !dec.Refused {
			t.Errorf("%q: DenyInfo = %q, Refused = %v, want %q", cmd, dec.DenyInfo, dec.Refused, want)
		}
	}
}
