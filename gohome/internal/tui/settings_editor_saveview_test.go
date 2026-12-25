package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func modelJSON(ctx int, extra string) string {
	return fmt.Sprintf(`{"wire": "openai", "baseURL": "http://h", "modelName": "m", "contextWindow": %d%s}`, ctx, extra)
}

func modelsJSON(def string, models ...string) string {
	return fmt.Sprintf(`{"defaultModel": %q, "modelConfig": {%s}}`, def, strings.Join(models, ", "))
}

func manyChanges(t *testing.T, n int) *saveFixture {
	t.Helper()
	var models []string
	for i := range n {
		models = append(models, fmt.Sprintf(`"m%02d": `, i)+modelJSON(200000, ""))
	}
	f := newSaveFixture(t, modelsJSON("m00", models...), `{}`)
	for i := range n {
		config.SetValue(f.e.objs[tabGlobal], []string{"modelConfig", fmt.Sprintf("m%02d", i), "contextWindow"}, json.RawMessage(`150000`))
	}
	return f
}

func TestSaveListSaysWhatIsHiddenAndScrolls(t *testing.T) {
	f := manyChanges(t, 30)
	f.e.SetMaxH(16)
	f.e.HandleInput(ctrlS)
	seen := map[string]bool{}
	look := func() string {
		lines := editorLines(f.e, 80)
		if len(lines) > 16 {
			t.Fatalf("%d lines, want at most 16", len(lines))
		}
		text := strings.Join(lines, "\n")
		shown := 0
		for i := range 30 {
			if name := fmt.Sprintf("modelConfig.m%02d.contextWindow  ", i); strings.Contains(text, name) {
				seen[name] = true
				shown++
			}
		}
		if want := fmt.Sprintf("… %d more changes", 30-shown); !strings.Contains(text, want) || !strings.Contains(text, "[ Save ]") {
			t.Fatalf("want %q and the buttons in:\n%s", want, text)
		}
		return text
	}
	first := look()
	for range 10 {
		f.e.HandleInput(seKey(tea.KeyPgDown))
		look()
	}
	if len(seen) != 30 {
		t.Errorf("saw %d of 30 changes", len(seen))
	}
	for range 10 {
		f.e.HandleInput(seKey(tea.KeyPgUp))
	}
	if look() != first {
		t.Error("PgUp does not go back to the top")
	}
}
