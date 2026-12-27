package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func sendShellReq(m *Model, command, pattern string, sudo bool) chan guard.ApprovalDecision {
	return sendReq(m, guard.ApprovalRequest{
		SessionID: "main", Tool: "shell", Input: jsonInput("command", command),
		SuggestedPattern: pattern, NeedsSudoPassword: sudo,
	})
}

func renderActiveApproval(m *Model) string {
	return StripAnsi(renderApprovalOverlay(m.activeApproval, 80, 0, "", ""))
}

func TestApproval_EmptyPatternShowsEditHint(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "git status; echo x", "", false)

	out := renderActiveApproval(m)
	if rowWith(out, "2  always  no rule yet") == "" || !strings.Contains(out, "e edit rule") {
		t.Errorf("edit hint missing:\n%s", out)
	}
}

func TestApproval_ArrowClearsPatternError(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendShellReq(m, "git status; echo x", "", false)

	typeRunes(m, "2")
	requireNoReply(t, ch)
	if m.activeApproval.patternErr == "" {
		t.Fatal("expected a pattern error after Allow always with no pattern")
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.activeApproval.patternErr != "" {
		t.Errorf("patternErr after Down: got %q, want empty", m.activeApproval.patternErr)
	}
	typeRunes(m, "2")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	if m.activeApproval.patternErr != "" {
		t.Errorf("patternErr after Up: got %q, want empty", m.activeApproval.patternErr)
	}
}

func TestApproval_SudoEmptyPatternNotAvailable(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendShellReq(m, "sudo ls; id", "", true)

	out := renderActiveApproval(m)
	if !strings.Contains(out, "2  always  not for this command") {
		t.Errorf("not-available label missing:\n%s", out)
	}
	if strings.Contains(out, "e edit") {
		t.Errorf("sudo prompt should not offer editing:\n%s", out)
	}

	typeRunes(m, "2")
	requireNoReply(t, ch)
	if m.activeApproval.stage == stagePassword {
		t.Error("Allow always opened the password stage")
	}
	const want = "Allow always is not available for this command"
	if m.activeApproval.patternErr != want {
		t.Errorf("patternErr: got %q, want %q", m.activeApproval.patternErr, want)
	}
}

func TestApproval_SudoPatternHasNoEditHint(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "sudo true", `^sudo true$`, true)

	out := renderActiveApproval(m)
	if !strings.Contains(out, "2  always  ^sudo true$") {
		t.Errorf("pattern missing:\n%s", out)
	}
	if strings.Contains(out, "e edit") {
		t.Errorf("sudo prompt should not offer editing:\n%s", out)
	}
}

func TestApproval_NonShellHasNoPatternEdit(t *testing.T) {
	m := sizedModel(80, 24)
	input, _ := json.Marshal(map[string]string{"query": "golang"})
	m.Update(ApprovalReqOn(guard.ApprovalRequest{SessionID: "main", Tool: "web_search", Input: input}, make(chan guard.ApprovalDecision, 1)))

	out := renderActiveApproval(m)
	if strings.Contains(out, "e edit") {
		t.Errorf("edit hint shown for non-shell tool:\n%s", out)
	}
	if !strings.Contains(out, "2  always  every web_search call") {
		t.Errorf("allow always label missing:\n%s", out)
	}

	m.Update(tuitest.Text("e"))
	if m.activeApproval == nil || m.activeApproval.stage == stageRule {
		t.Errorf("e opened the pattern editor on a non-shell prompt")
	}
}

func sendFetchReq(m *Model, url, host string) chan guard.ApprovalDecision {
	return sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "web_fetch", Input: jsonInput("url", url), SuggestedPattern: host})
}

func TestApproval_WebFetchSavesHost(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendFetchReq(m, "https://docs.python.org/3/", "docs.python.org")

	out := renderActiveApproval(m)
	if !strings.Contains(out, "2  always  docs.python.org") {
		t.Errorf("host not shown:\n%s", out)
	}
	m.Update(tuitest.Text("2"))
	dec := <-ch
	if dec.Outcome != guard.AllowAlways || dec.SavedPattern != "docs.python.org" {
		t.Errorf("decision = %+v, want AllowAlways with docs.python.org", dec)
	}
}

func TestApproval_WebFetchEditHost(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendFetchReq(m, "https://api.github.com/x", "api.github.com")

	m.Update(tuitest.Text("e"))
	if m.activeApproval.stage != stageRule {
		t.Fatal("e did not open the host editor")
	}
	m.activeApproval.patternInput.SetValue("https://github.com/x")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeApproval.stage != stageRule || m.activeApproval.patternErr == "" {
		t.Fatalf("invalid host accepted: editing=%v err=%q", m.activeApproval.stage == stageRule, m.activeApproval.patternErr)
	}
	m.activeApproval.patternInput.SetValue("*.GitHub.com")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeApproval.stage == stageRule {
		t.Fatalf("valid host rejected: %q", m.activeApproval.patternErr)
	}
	m.Update(tuitest.Text("2"))
	if dec := <-ch; dec.SavedPattern != "*.github.com" {
		t.Errorf("SavedPattern = %q, want *.github.com", dec.SavedPattern)
	}
}

func TestApproval_WebFetchEmptyHostAllowsTool(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendFetchReq(m, "https://example.com/", "example.com")

	m.Update(tuitest.Text("e"))
	m.activeApproval.patternInput.SetValue("")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if out := renderActiveApproval(m); !strings.Contains(out, "2  always  every web_fetch call") {
		t.Errorf("empty host label missing:\n%s", out)
	}
	m.Update(tuitest.Text("2"))
	if dec := <-ch; dec != (guard.ApprovalDecision{Outcome: guard.AllowAlways, EveryURL: true}) {
		t.Errorf("decision = %+v, want AllowAlways for every URL", dec)
	}
}

func suggestedReq(tool string, input []byte) guard.ApprovalRequest {
	req := guard.ApprovalRequest{SessionID: "main", Tool: tool, Input: input}
	req.SuggestedPattern, req.PatternWarning = guard.Suggest(tool, input)
	return req
}

func TestApproval_SuggestedRuleShowsItsWarning(t *testing.T) {
	const warning = "Warning: this rule lets xargs run code from its arguments"
	m := sizedModel(80, 24)
	sendReq(m, suggestedReq("shell", jsonInput("command", "xargs echo")))
	if out := viewText(m); rowWith(out, "2  always  ^xargs echo$") == "" || rowWith(out, warning) == "" {
		t.Errorf("no rule with its warning:\n%s", out)
	}
	typeRunes(m, "e")
	m.activeApproval.patternInput.SetValue("^git status")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if out := viewText(m); rowWith(out, "^git status") == "" || strings.Contains(out, "Warning:") {
		t.Errorf("want the edited rule without a warning:\n%s", out)
	}
	m = sizedModel(80, 24)
	sendReq(m, suggestedReq("shell", jsonInput("command", "git status")))
	if out := viewText(m); strings.Contains(out, "Warning:") {
		t.Errorf("warning for a plain rule:\n%s", out)
	}
}

func TestApproval_WebFetchWithoutHostSavesNoRule(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendReq(m, suggestedReq("web_fetch", jsonInput("url", "https://my_münchen.de/")))
	if out := viewText(m); rowWith(out, "2  always  no rule yet") == "" || strings.Contains(out, "every web_fetch call") {
		t.Errorf("want no rule offered:\n%s", out)
	}
	typeRunes(m, "2")
	if m.activeApproval == nil {
		t.Fatalf("Allow always was accepted without a host: %+v", <-ch)
	}
	if out := viewText(m); rowWith(out, "Error: there is no host to save") == "" {
		t.Errorf("no error shown:\n%s", out)
	}

	typeRunes(m, "e")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if out := viewText(m); strings.Contains(out, "every web_fetch call") {
		t.Errorf("Esc in the editor chose every URL:\n%s", out)
	}

	typeRunes(m, "e")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if out := viewText(m); rowWith(out, "2  always  every web_fetch call") == "" {
		t.Errorf("an emptied field must offer every URL:\n%s", out)
	}

	typeRunes(m, "e")
	m.activeApproval.patternInput.SetValue("example.com")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	typeRunes(m, "2")
	if dec := <-ch; dec != (guard.ApprovalDecision{Outcome: guard.AllowAlways, SavedPattern: "example.com"}) {
		t.Errorf("decision = %+v, want only the typed host", dec)
	}
}

func TestApproval_WebFetchShowsLookalikeHostInASCII(t *testing.T) {
	const ascii = "xn--pple-43d.com"
	m := sizedModel(80, 24)
	ch := sendReq(m, suggestedReq("web_fetch", jsonInput("url", "https://аpple.com/")))
	if out := viewText(m); rowWith(out, "2  always  "+ascii) == "" {
		t.Errorf("the ASCII form is not shown:\n%s", out)
	}
	typeRunes(m, "e")
	m.activeApproval.patternInput.SetValue("*.аpple.com")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if out := viewText(m); rowWith(out, "2  always  *."+ascii) == "" {
		t.Errorf("a typed host is not shown in ASCII:\n%s", out)
	}
	typeRunes(m, "2")
	if dec := <-ch; dec.SavedPattern != "*."+ascii {
		t.Errorf("SavedPattern = %q, want %q", dec.SavedPattern, "*."+ascii)
	}
}

func TestApproval_WebFetchNamesTheRealHostBelowTheURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://\u0430pple.com/":                                "goes to xn--pple-43d.com",
		"https://\u0430pple.com/" + strings.Repeat("long/", 200): "goes to xn--pple-43d.com",
		"https://\u212aube.com/":                                 "goes to kube.com",
		"https://%D0%B0pple.com/":                                "goes to xn--pple-43d.com",
		"https://Example.COM./x":                                 "",
		"https://[::1]/":                                         "",
	} {
		m := sizedModel(80, 24)
		sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "web_fetch", Input: jsonInput("url", url)})
		out := viewText(m)
		if want == "" && strings.Contains(out, "goes to") || want != "" && rowWith(out, want) == "" {
			t.Errorf("%.40s: want %q in:\n%s", url, want, out)
		}
	}
}

func TestEditingTheRuleDropsTheOldError(t *testing.T) {
	m := sizedModel(100, 30)
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
	typeRunes(m, "2")
	requireView(t, m, "Error: ")
	typeRunes(m, "e")
	if out := viewText(m); strings.Contains(out, "Error: ") {
		t.Errorf("the old error is still shown:\n%s", out)
	}
}
