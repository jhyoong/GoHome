package guard

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type fakeClassifier struct {
	verdict Verdict
	err     error
	calls   int
	during  func()
}

func (f *fakeClassifier) Classify(ctx context.Context, _ string, _ json.RawMessage) (Verdict, error) {
	f.calls++
	if f.during != nil {
		f.during()
	}
	return f.verdict, f.err
}

func TestAuto_Decisions(t *testing.T) {
	withGOOS(t, "linux")
	safe, dangerous := Verdict{Safe: true, Reason: "runs tests"}, Verdict{Reason: "drops the database"}
	allow := func(reason string) Decision { return Decision{Allow: true, Reason: reason} }
	withPassword := func(reason string) Decision {
		return Decision{Allow: true, Reason: reason, SudoPassword: "pw"}
	}
	denied := Decision{Reason: "user_denied"}
	yoloOn := func(g *Guard) { g.SetYolo(true) }
	autoOff := func(g *Guard) { g.SetAuto(false) }
	fetch := json.RawMessage(fetchInput("https://example.com/?q=1"))
	type request struct {
		reason, err, suggested string
		passwordOnly           bool
	}
	for _, tc := range []struct {
		name       string
		tool       string
		input      json.RawMessage
		classifier fakeClassifier
		during     func(*Guard)
		calls      int
		answer     ApprovalOutcome
		asked      *request
		want       Decision
	}{
		{"denylist wins", "shell", shellInput("rm -rf /"), fakeClassifier{verdict: safe}, nil, 0, "", nil,
			Decision{Reason: "denylisted", Refused: true, DenyInfo: "command denied by denylist: matched pattern 'rm -rf /'"}},
		{"rule", "shell", shellInput("ls -la"), fakeClassifier{verdict: dangerous}, nil, 0, "", nil, allow("whitelisted")},
		{"read", "read", json.RawMessage(`{}`), fakeClassifier{verdict: dangerous}, nil, 0, "", nil, allow("auto_safe")},
		{"subagent", "subagent", json.RawMessage(`{}`), fakeClassifier{verdict: dangerous}, nil, 0, "", nil, allow("auto_safe")},
		{"safe", "shell", shellInput("make"), fakeClassifier{verdict: safe}, nil, 1, "", nil, allow("auto_safe")},
		{"safe web_search", "web_search", json.RawMessage(`{"query":"go"}`), fakeClassifier{verdict: safe}, nil, 1, "", nil, allow("auto_safe")},
		{"safe sudo", "shell", shellInput("sudo ls"), fakeClassifier{verdict: safe}, nil, 1, AllowOnce, &request{passwordOnly: true}, withPassword("auto_safe")},
		{"dangerous", "shell", shellInput("make"), fakeClassifier{verdict: dangerous}, nil, 1, Deny, &request{reason: dangerous.Reason}, denied},
		{"dangerous web_fetch keeps the host", "web_fetch", fetch, fakeClassifier{verdict: dangerous}, nil, 1, Deny,
			&request{reason: dangerous.Reason, suggested: "example.com"}, denied},
		{"error", "shell", shellInput("make"), fakeClassifier{err: errors.New("timeout")}, nil, 1, AllowOnce, &request{err: "timeout", suggested: "^make$"}, allow("user_once")},
		{"yolo on during a safe verdict", "shell", shellInput("make"), fakeClassifier{verdict: safe}, yoloOn, 1, Deny, nil, allow("yolo")},
		{"yolo on during a dangerous verdict", "shell", shellInput("make"), fakeClassifier{verdict: dangerous}, yoloOn, 1, Deny, nil, allow("yolo")},
		{"yolo on during, sudo", "shell", shellInput("sudo ls"), fakeClassifier{verdict: dangerous}, yoloOn, 1, AllowOnce, &request{passwordOnly: true}, withPassword("yolo")},
		{"auto off during a safe verdict", "shell", shellInput("make"), fakeClassifier{verdict: safe}, autoOff, 1, Deny, &request{suggested: "^make$"}, denied},
		{"auto off during a dangerous verdict", "shell", shellInput("make"), fakeClassifier{verdict: dangerous}, autoOff, 1, Deny, &request{suggested: "^make$"}, denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fe := &fakeFrontend{response: ApprovalDecision{Outcome: tc.answer, SudoPassword: "pw"}}
			fc := &tc.classifier
			g := NewGuard(shellRules("^ls"), fe, CompileDenylist([]string{"rm -rf /"}))
			g.SetClassifier(fc)
			g.SetAuto(true)
			if tc.during != nil {
				fc.during = func() { tc.during(g) }
			}
			got := check(t, g, tc.tool, tc.input)
			got.Summary = ""
			if got != tc.want || fc.calls != tc.calls {
				t.Errorf("decision = %+v after %d classifier calls, want %+v after %d", got, fc.calls, tc.want, tc.calls)
			}
			if fe.called != (tc.asked != nil) {
				t.Fatalf("asked = %v, want %v", fe.called, tc.asked != nil)
			}
			r := fe.lastReq
			if tc.asked != nil && *tc.asked != (request{r.AutoReason, r.AutoError, r.SuggestedPattern, r.PasswordOnly}) {
				t.Errorf("request = %+v, want %+v", r, *tc.asked)
			}
		})
	}
}

func TestAutoNilClassifierPrompts(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := newTestGuard(shellRules(), fe)
	g.SetAuto(true)
	check(t, g, "shell", shellInput("make"))
	if !fe.called || fe.lastReq.AutoError != "no classifier configured" {
		t.Errorf("frontend called=%v AutoError=%q", fe.called, fe.lastReq.AutoError)
	}
}

func TestAutoCancelledContextNoPrompt(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := newTestGuard(shellRules(), fe)
	g.SetClassifier(&fakeClassifier{during: cancel})
	g.SetAuto(true)

	_, err := g.Check(ctx, "s", "shell", shellInput("make"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err: got %v, want context.Canceled", err)
	}
	if fe.called {
		t.Error("frontend should not be called after cancel")
	}
}

func TestAutoYoloMutuallyExclusive(t *testing.T) {
	g := newTestGuard(shellRules(), &fakeFrontend{})
	for i, step := range []struct {
		set        func()
		yolo, auto bool
	}{
		{func() { g.SetAuto(true) }, false, true},
		{func() { g.SetYolo(true) }, true, false},
		{func() { g.SetAuto(true) }, false, true},
		{func() { g.SetYolo(false) }, false, true},
		{func() { g.SetAuto(false) }, false, false},
	} {
		if step.set(); g.Yolo() != step.yolo || g.Auto() != step.auto {
			t.Errorf("step %d: yolo=%v auto=%v, want %v and %v", i, g.Yolo(), g.Auto(), step.yolo, step.auto)
		}
	}
}

func TestAutoOffNoClassifier(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	fc := &fakeClassifier{verdict: Verdict{Safe: true}}
	g := newTestGuard(shellRules(), fe)
	g.SetClassifier(fc)

	check(t, g, "shell", shellInput("make"))
	if fc.calls != 0 {
		t.Errorf("classifier calls: %d", fc.calls)
	}
	if !fe.called || fe.lastReq.AutoReason != "" {
		t.Errorf("frontend called=%v AutoReason=%q", fe.called, fe.lastReq.AutoReason)
	}
}
