package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const indentedCommand = "python3 - <<'E'\nfor x in y:\n    if x:\n\t\trm(x)\n    keep(x)\nE"

func requireRowEnds(t *testing.T, out string, want ...string) {
	t.Helper()
	var rows []string
	for l := range strings.SplitSeq(out, "\n") {
		rows = append(rows, strings.TrimRight(l, " "))
	}
	for _, w := range want {
		found := false
		for _, r := range rows {
			found = found || r == w
		}
		if !found {
			t.Errorf("no row %q:\n%s", w, out)
		}
	}
}

func TestApprovalKeepsIndentation(t *testing.T) {
	m := sizedModel(80, 30)
	sendShellReq(m, indentedCommand, "", false)
	requireRowEnds(t, viewText(m), "  $ python3 - <<'E'", "  > for x in y:", "  >     if x: ...")
	m.Update(tuitest.Text("v"))
	requireRowEnds(t, viewText(m), "  >     if x:", "  >         rm(x)", "  >     keep(x)", "  > E")
}

func TestDeepIndentLevelsAreToldApart(t *testing.T) {
	pad := func(n int, s string) string { return strings.Repeat(" ", n) + s }
	command := pad(200, "if dry:\n") + pad(204, "log(x)\n") + pad(200, "rm(x)")
	for _, w := range []int{20, 24, 40, 120} {
		prompt := sizedModel(w, 40)
		sendShellReq(prompt, command, "", false)
		prompt.Update(tuitest.Text("v"))
		entries := []TimelineEntry{{Kind: KindUser, Text: command}}
		for want, out := range map[string]string{
			"$ [200] if dry: > [204] log(x) > [200] rm(x)": viewText(prompt),
			"[200] if dry: [204] log(x) [200] rm(x)":       StripAnsi(strings.Join(NewChat(&entries, 40).Render(w), "\n")),
		} {
			requireMaxWidth(t, out, w)
			joined := strings.Join(strings.Fields(strings.ReplaceAll(out, " spaces]", "]")), " ")
			if !strings.Contains(joined, want) {
				t.Errorf("width %d: want %q:\n%s", w, want, out)
			}
		}
	}
}

func TestApprovalNormalNestingHasNoMark(t *testing.T) {
	m := sizedModel(80, 40)
	var lines []string
	for depth := range 9 {
		lines = append(lines, strings.Repeat("    ", depth)+"if x:")
	}
	sendShellReq(m, strings.Join(lines, "\n"), "", false)
	m.Update(tuitest.Text("v"))
	requireRowEnds(t, viewText(m), "  > "+strings.Repeat("    ", 8)+"if x:")
	if strings.Contains(viewText(m), "[") {
		t.Errorf("a mark is shown:\n%s", viewText(m))
	}
}

func TestSentMessageKeepsIndentation(t *testing.T) {
	m := pasteModel()
	paste(m, "\n    if x:\n        y()\n\n")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	want := "    if x:\n        y()"
	if got := m.lastSend.in.Text; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	requireRowEnds(t, viewText(m), "› >     if x:", "            y()")
	m.editor.HistoryPrev()
	if got := m.editor.Value(); got != want {
		t.Errorf("recalled %q, want %q", got, want)
	}
}

func TestUserEntryWithTabsFitsTheWindow(t *testing.T) {
	entries := []TimelineEntry{{Kind: KindUser, Text: "all:\n\t\t\tgo build ./one ./two ./three"}}
	out := StripAnsi(strings.Join(NewChat(&entries, 20).Render(40), "\n"))
	requireMaxWidth(t, out, 40)
	requireRowEnds(t, out, "  > all:", "                go build ./one ./two", "                ./three")
}

func TestWizardSummaryKeepsIndentation(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.configName = "claude"
	w.step = wizardStepConfirm
	w.rebuildConfirmStep()
	requireRowEnds(t, StripAnsi(strings.Join(w.Render(80), "\n")), "  Config name:  claude")
}
