package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

func plainFrame(m *Model) string { return StripAnsi(m.View().Content) }

// rowWith returns the first line of out that holds every text, or "".
func rowWith(out string, texts ...string) string {
next:
	for _, l := range strings.Split(out, "\n") {
		for _, s := range texts {
			if !strings.Contains(l, s) {
				continue next
			}
		}
		return l
	}
	return ""
}

func TestApprovalTwoColumns(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "go build ./...", "^go build", false)
	out := plainFrame(m)
	for _, row := range [][]string{
		{"━━ Allow this shell command? ━"},
		{"$ go build ./..."},
		{"Allow", "Deny"},
		{" › 1  once", "3  and stop the run"},
		{"2  always  ^go build", "4  and tell it what to do instead"},
		{"5  and let it try another way"},
		{"arrows choose · Enter confirm · e edit rule · Esc deny and stop"},
	} {
		if rowWith(out, row...) == "" {
			t.Errorf("no row with %q:\n%s", row, out)
		}
	}
}

func TestApprovalOneColumnNarrow(t *testing.T) {
	m := sizedModel(69, 24)
	sendShellReq(m, "go build ./...", "^go build", false)
	out := plainFrame(m)
	for _, want := range []string{
		" › 1  Allow once", "2  Allow always  ^go build", "3  Deny and stop the run",
		"4  Deny and tell it what to do instead", "5  Deny and let it try another way",
	} {
		if rowWith(out, want) == "" {
			t.Errorf("no row with %q:\n%s", want, out)
		}
	}
	if rowWith(out, "Allow once", "Deny") != "" {
		t.Errorf("two options share a row:\n%s", out)
	}
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	if rowWith(plainFrame(m), "1  once", "3  and stop the run") == "" {
		t.Errorf("want two columns at width 70:\n%s", plainFrame(m))
	}
}

// The user must see all of a rule before saving it.
func TestApprovalLongRuleShownWhole(t *testing.T) {
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, n := range []int{25, 90, 1500} {
		rule := "^" + strings.Repeat("abcdefghi-", n/10+1)[:n-1]
		m := sizedModel(80, 24)
		sendShellReq(m, "make", rule, false)
		seen := squash(plainFrame(m))
		if (rowWith(plainFrame(m), "1  Allow once") == "" && rowWith(plainFrame(m), "1  once") == "") || rowWith(plainFrame(m), "Esc deny and stop") == "" {
			t.Errorf("%d columns: options missing:\n%s", n, plainFrame(m))
		}
		if n < 1000 {
			if !strings.Contains(seen, rule) {
				t.Errorf("%d columns: the rule is not whole:\n%s", n, plainFrame(m))
			}
			continue
		}
		// Too long for the window: it scrolls to its end.
		if m.activeApproval.ruleScroll.max == 0 {
			t.Fatalf("the rule does not scroll:\n%s", plainFrame(m))
		}
		for range 40 {
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
			m.View()
		}
		if !strings.Contains(squash(plainFrame(m)), rule[len(rule)-60:]) {
			t.Errorf("the end of the rule is not reachable:\n%s", plainFrame(m))
		}
	}
}

func TestApprovalColumnKeys(t *testing.T) {
	left, right := tea.KeyPressMsg{Code: tea.KeyLeft}, tea.KeyPressMsg{Code: tea.KeyRight}
	for _, c := range []struct {
		width, from, want int
		key               tea.KeyPressMsg
	}{
		{80, 0, 2, right}, {80, 1, 3, right}, {80, 2, 2, right}, {80, 4, 4, right},
		{80, 2, 0, left}, {80, 3, 1, left}, {80, 4, 1, left}, {80, 0, 0, left},
		{60, 0, 0, right}, {60, 3, 3, left},
	} {
		m := sizedModel(c.width, 24)
		sendShellReq(m, "go build ./...", "^go build", false)
		m.activeApproval.selected = c.from
		m.View()
		pressKey(m, c.key)
		if got := m.activeApproval.selected; got != c.want {
			t.Errorf("width %d, %s from %d: selected %d, want %d", c.width, c.key.String(), c.from, got, c.want)
		}
	}
}

func TestApprovalSubagentSource(t *testing.T) {
	m := sizedModel(80, 24)
	addChild(m, "c1", "Write tests for the parser", true, "")
	sendReq(m, guard.ApprovalRequest{SessionID: "c1", Tool: "shell", Input: jsonInput("command", "git status"), SuggestedPattern: "^git status"})
	out := plainFrame(m)
	if rowWith(out, "Allow this shell command?", "◐ Write tests for the parser ━━") == "" {
		t.Errorf("the task is not on the title line:\n%s", out)
	}
	if rowWith(out, "and stop the subagent") == "" || strings.Contains(out, "[c1] shell") {
		t.Errorf("want 'and stop the subagent' and no session ID:\n%s", out)
	}
	m.focused = "c1"
	if row := rowWith(plainFrame(m), "Allow this shell command?"); strings.Contains(row, "Write tests") {
		t.Errorf("the source shows in its own view: %q", row)
	}
}

func TestApprovalQueueCount(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "make one", "", false)
	sendShellReq(m, "make two", "", false)
	if rowWith(plainFrame(m), "Allow this shell command?", "+1 waiting ━━") == "" {
		t.Errorf("no count of waiting prompts:\n%s", plainFrame(m))
	}
	typeRunes(m, "1")
	if out := plainFrame(m); strings.Contains(out, "waiting ━━") || !strings.Contains(out, "make two") {
		t.Errorf("want the second prompt without a count:\n%s", out)
	}
}

func TestApprovalShortWindow(t *testing.T) {
	m := sizedModel(80, 12)
	in, _ := json.Marshal(map[string]string{"command": strings.Repeat("echo word ", 40) + "\u202e"})
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: in, Dir: "/tmp/other",
		AutoReason: strings.Repeat("a long reason ", 30), SuggestedPattern: "^echo word"})
	out := plainFrame(m)
	if n := strings.Count(out, "\n") + 1; n > 12 {
		t.Errorf("%d lines, want at most 12:\n%s", n, out)
	}
	for _, want := range []string{"$ echo word", "1  once", "5  and let it try", controlCharWarning, "Esc deny and stop"} {
		if rowWith(out, want) == "" {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
}

func TestApprovalFields(t *testing.T) {
	m := sizedModel(80, 24)
	sendShellReq(m, "go build ./...", "^go build", false)
	typeRunes(m, "e")
	out := plainFrame(m)
	if rowWith(out, "Allow always for commands that match this rule") == "" || rowWith(out, "> ^go build") == "" ||
		rowWith(out, "Enter keep rule · Esc cancel") == "" || strings.Contains(out, "1  once") {
		t.Errorf("rule field:\n%s", out)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	typeRunes(m, "4")
	typeRunes(m, "use make "+strings.Repeat("x", 100))
	out = plainFrame(m)
	if rowWith(out, "Tell it what to do instead") == "" || rowWith(out, "Enter deny and send · Esc back") == "" || rowWith(out, "xxxx") == "" {
		t.Errorf("steer field:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if VisualWidth(l) > 80 {
			t.Errorf("line too wide: %q", l)
		}
	}
}

func TestApprovalTitles(t *testing.T) {
	for tool, want := range map[string]string{
		"shell": "Allow this shell command?", "edit": "Allow this edit?", "write": "Allow this file write?",
		"web_fetch": "Allow this web fetch?", "web_search": "Allow this web_search call?",
	} {
		m := sizedModel(80, 24)
		sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: tool, Input: []byte(`{}`)})
		if rowWith(plainFrame(m), want) == "" {
			t.Errorf("%s: no %q:\n%s", tool, want, plainFrame(m))
		}
	}
}

// Tabs and newlines in the call, the tool name or the folder must not break
// the layout: the frame has as many lines as it should, none too wide.
func TestApprovalTabsAndNewlines(t *testing.T) {
	m := sizedModel(80, 24)
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "a\nb\tc", Input: []byte(`{}`), Dir: "/tmp/x\ny"})
	out := plainFrame(m)
	if rowWith(out, "Allow this a b") == "" || rowWith(out, "in /tmp/x y") == "" {
		t.Errorf("want the tool name and the folder on one line each:\n%s", out)
	}
	m = sizedModel(80, 24)
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "if x; then\n\techo "+strings.Repeat("\ty", 40)+"\nfi")})
	out = plainFrame(m)
	if strings.Contains(out, "\t") {
		t.Errorf("a tab is left in the frame:\n%q", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if VisualWidth(l) > 80 {
			t.Errorf("line too wide: %q", l)
		}
	}
}
