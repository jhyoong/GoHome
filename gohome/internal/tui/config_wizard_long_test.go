package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func wizardWithAppend(t *testing.T, m *Model, text string) *ConfigWizard {
	t.Helper()
	sp, err := json.Marshal(map[string]string{"append": text})
	if err != nil {
		t.Fatal(err)
	}
	current := currentObj(t, currentFull)
	current["systemPrompt"] = sp
	m.ShowStartupWizard(WizardOptions{Path: "/x/settings.json", Current: current}, func(string, []string) {}, nil)
	w := m.activeModal.(*ConfigWizard)
	for w.step != wizardStepSystemPromptAppend {
		pressEnter(w, 1)
	}
	return w
}

func requireRowsFit(t *testing.T, m *Model, width, height int) {
	t.Helper()
	out := viewText(m)
	requireMaxWidth(t, out, width)
	if n := strings.Count(out, "\n") + 1; n > height {
		t.Errorf("view has %d rows, window has %d:\n%s", n, height, out)
	}
}

func TestWizardLongValueKeepsChoicesVisible(t *testing.T) {
	text := strings.TrimSuffix(strings.Repeat("always run the tests first\n", 30), "\n")
	for _, size := range [][2]int{{80, 24}, {60, 14}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := sizedModel(size[0], size[1])
			w := wizardWithAppend(t, m, text)
			requireView(t, m, `Keep current: always run the tests first\nalways`, "…", "No extra instructions", "Add instructions")
			requireRowsFit(t, m, size[0], size[1])

			for w.step != wizardStepConfirm {
				pressEnter(w, 1)
			}
			if w.appendText != text {
				t.Errorf("kept %q, want the whole text", w.appendText)
			}
			requireView(t, m, "Save", "Cancel")
			requireRowsFit(t, m, size[0], size[1])
			if size[1] == 24 {
				requireView(t, m, `Extra prompt: always run the tests first\nalways`, "Selection:", "Inline code:")
			}
		})
	}
}

func TestWizardShowsCodesInCurrentValues(t *testing.T) {
	m := sizedModel(80, 24)
	w := wizardWithAppend(t, m, "a\x1b[8mb")
	requireView(t, m, `Keep current: a\x1b[8mb`)
	if strings.Contains(m.View().Content, "\x1b[8m") {
		t.Error("the choice has a raw escape sequence")
	}
	for w.step != wizardStepConfirm {
		pressEnter(w, 1)
	}
	requireView(t, m, `Extra prompt: a\x1b[8mb`)
	if strings.Contains(m.View().Content, "\x1b[8m") {
		t.Error("the summary has a raw escape sequence")
	}
}
