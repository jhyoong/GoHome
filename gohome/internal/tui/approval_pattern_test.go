package tui

import (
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

func TestAllowAlwaysOption(t *testing.T) {
	for name, c := range map[string]struct {
		req        guard.ApprovalRequest
		label, err string
		editable   bool
	}{
		"no rule": {guard.ApprovalRequest{Tool: "shell", Input: jsonInput("command", "git status; echo x")},
			"no rule yet", "pattern is empty", true},
		"sudo without a rule": {guard.ApprovalRequest{Tool: "shell", Input: jsonInput("command", "sudo ls; id"), NeedsSudoPassword: true},
			"not for this command", "Allow always is not available for this command", false},
		"sudo": {guard.ApprovalRequest{Tool: "shell", Input: jsonInput("command", "sudo true"), SuggestedPattern: "^sudo true$", NeedsSudoPassword: true},
			"^sudo true$", "", false},
		"other tool": {guard.ApprovalRequest{Tool: "web_search", Input: jsonInput("query", "golang")}, "every web_search call", "", false},
		"config file": {guard.ApprovalRequest{Tool: "write", Input: jsonInput("path", "/home/u/.gohome/settings.json"), ConfigWrite: true},
			"not for this file", "Allow always is not for gohome config or skill files", false},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(80, 24)
			c.req.SessionID = "main"
			ch := sendReq(m, c.req)
			out := renderActiveApproval(m)
			if rowWith(out, "2  always  "+c.label) == "" || strings.Contains(out, "e edit rule") != c.editable {
				t.Errorf("want the label %q, editable %v:\n%s", c.label, c.editable, out)
			}
			if c.err != "" {
				typeRunes(m, "2")
				requireNoReply(t, ch)
				if ap := m.activeApproval; ap.patternErr != c.err || ap.stage != stageMenu {
					t.Errorf("key 2: stage %d, error %q, want %q", ap.stage, ap.patternErr, c.err)
				}
			}
			typeRunes(m, "e")
			if (m.activeApproval.stage == stageRule) != c.editable {
				t.Errorf("key e: stage %d, editable %v", m.activeApproval.stage, c.editable)
			}
		})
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

func TestApproval_PatternEditValidates(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "python -m pytest", "", false)
	typeRunes(m, "e")
	m.activeApproval.patternInput.SetValue("^bash")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeApproval.stage != stageRule || m.activeApproval.patternErr == "" {
		t.Fatalf("^bash should stay in edit mode with an error: editing=%v err=%q",
			m.activeApproval.stage == stageRule, m.activeApproval.patternErr)
	}
	m.activeApproval.patternInput.SetValue("^python -m pytest")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeApproval.stage == stageRule {
		t.Fatalf("pattern should be accepted, err=%q", m.activeApproval.patternErr)
	}
	out := renderActiveApproval(m)
	if !strings.Contains(out, "Warning: this rule lets python run code from its arguments") {
		t.Errorf("warning missing:\n%s", out)
	}
}
