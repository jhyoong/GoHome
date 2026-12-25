package tui

import (
	"encoding/json"
	"fmt"
	"os"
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

var (
	keepA     = `"a": ` + modelJSON(200000, "")
	diskB     = `"b": ` + modelJSON(200000, "")
	diskBKey  = `"b": ` + modelJSON(200000, `, "apiKey": "k"`)
	renameToC = func(t *testing.T, e *SettingsEditor) { rename(t, e, "b", "c") }
	deleteB   = func(t *testing.T, e *SettingsEditor) {
		openModel(t, e, "b")
		e.HandleInput(seRune('x'))
		e.HandleInput(seRune('y'))
	}
	editB = func(t *testing.T, e *SettingsEditor) {
		openModel(t, e, "b")
		setField(t, e, "contextWindow", "150000")
		e.HandleInput(seKey(tea.KeyEsc))
	}
)

func rename(t *testing.T, e *SettingsEditor, from, to string) {
	t.Helper()
	openModel(t, e, from)
	e.HandleInput(seRune('n'))
	backspaces(e, len(from))
	seType(e, to)
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandleInput(seKey(tea.KeyEsc))
	if e.naming != nil || e.screen != screenMain {
		t.Fatalf("rename %s to %s failed", from, to)
	}
}

func addModel(t *testing.T, e *SettingsEditor, name string) {
	t.Helper()
	config.SetValue(e.objs[e.tab], []string{"modelConfig", name}, json.RawMessage(modelJSON(130000, "")))
}

func saveAndReload(t *testing.T, e *SettingsEditor) string {
	t.Helper()
	e.HandleInput(ctrlS)
	e.HandleInput(seKey(tea.KeyEnter))
	if !e.stale {
		t.Fatalf("the save was not refused: %s", e.saveErr)
	}
	e.HandleInput(seRune('r'))
	return strings.Join(strings.Fields(strings.Join(editorLines(e, 80), " ")), " ")
}

func TestReloadOfModelsChangedOnDisk(t *testing.T) {
	start := modelsJSON("a", keepA, diskB)
	project := func(edit func(t *testing.T, e *SettingsEditor)) func(t *testing.T, e *SettingsEditor) {
		return func(t *testing.T, e *SettingsEditor) {
			e.HandleInput(seKey(tea.KeyTab))
			edit(t, e)
		}
	}
	for _, c := range []struct {
		name, start, disk string
		edit              func(t *testing.T, e *SettingsEditor)
		note              string
		want, wantProject string
	}{
		{"rename, model changed", start, modelsJSON("a", keepA, diskBKey), renameToC,
			"Model b was changed by another program. Your rename was dropped.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"rename of the default, model changed", modelsJSON("b", keepA, diskB), modelsJSON("b", keepA, diskBKey), renameToC,
			"Your rename was dropped.", modelsJSON("b", keepA, diskBKey), `{}`},
		{"rename and new default, model changed", start, modelsJSON("a", keepA, diskBKey), func(t *testing.T, e *SettingsEditor) {
			renameToC(t, e)
			e.objs[tabGlobal]["defaultModel"] = json.RawMessage(`"c"`)
		}, "Your rename was dropped.", modelsJSON("b", keepA, diskBKey), `{}`},
		{"rename twice, model changed", start, modelsJSON("a", keepA, diskBKey), func(t *testing.T, e *SettingsEditor) {
			renameToC(t, e)
			rename(t, e, "c", "d")
		}, "Model b was changed by another program. Your rename was dropped.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"rename and edit, model changed", start, modelsJSON("a", keepA, diskBKey), func(t *testing.T, e *SettingsEditor) {
			editB(t, e)
			renameToC(t, e)
		}, "Your rename and edits were dropped.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"rename, model deleted", start, modelsJSON("a", keepA), renameToC,
			"Model b was deleted by another program. Your rename was dropped.", modelsJSON("a", keepA), `{}`},
		{"rename, new name taken", start, modelsJSON("a", keepA, diskB, `"c": `+modelJSON(140000, "")), renameToC,
			"Model c was added by another program. Your rename of b was dropped.", modelsJSON("a", keepA, diskB, `"c": `+modelJSON(140000, "")), `{}`},
		{"swapped names, one changed", start, modelsJSON("a", keepA, diskBKey), func(t *testing.T, e *SettingsEditor) {
			rename(t, e, "a", "x")
			rename(t, e, "b", "a")
			rename(t, e, "x", "b")
		}, "Your rename of a was dropped.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"chain of names, one changed", start, modelsJSON("a", keepA, diskBKey), func(t *testing.T, e *SettingsEditor) {
			rename(t, e, "a", "x")
			rename(t, e, "b", "a")
		}, "Your rename of a was dropped too.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"rename, another model changed", start, modelsJSON("a", `"a": `+modelJSON(190000, ""), diskB), renameToC,
			"", modelsJSON("a", `"a": `+modelJSON(190000, ""), `"c": `+modelJSON(200000, "")), `{}`},
		{"delete, model changed", start, modelsJSON("a", keepA, diskBKey), deleteB,
			"Model b was changed by another program. Your delete was dropped.", modelsJSON("a", keepA, diskBKey), `{}`},
		{"delete, model deleted", start, modelsJSON("a", keepA), deleteB, "", modelsJSON("a", keepA), `{}`},
		{"delete of every model, one added", modelsJSON("a", keepA), modelsJSON("a", keepA, `"n": `+modelJSON(140000, "")), func(t *testing.T, e *SettingsEditor) {
			openModel(t, e, "a")
			e.HandleInput(seRune('x'))
			e.HandleInput(seRune('y'))
		}, "", modelsJSON("a", `"n": `+modelJSON(140000, "")), `{}`},
		{"field edit, model deleted", start, modelsJSON("a", keepA), editB,
			"Model b was deleted by another program. Your edits to it were dropped.", modelsJSON("a", keepA), `{}`},
		{"field edit, model renamed", start, modelsJSON("a", keepA, `"z": `+modelJSON(200000, "")), editB,
			"Your edits to it were dropped.", modelsJSON("a", keepA, `"z": `+modelJSON(200000, "")), `{}`},
		{"field edit, another field changed", start, modelsJSON("a", keepA, diskBKey), editB,
			"", modelsJSON("a", keepA, `"b": `+modelJSON(150000, `, "apiKey": "k"`)), `{}`},
		{"project field edit, global model deleted", start, modelsJSON("a", keepA), project(editB),
			"Model b is no longer in the global file. Your edits to it were dropped.", modelsJSON("a", keepA), `{}`},
		{"added model", start, modelsJSON("a", keepA), func(t *testing.T, e *SettingsEditor) { addModel(t, e, "n") },
			"", modelsJSON("a", keepA, `"n": `+modelJSON(130000, "")), `{}`},
		{"added model, name taken", start, modelsJSON("a", keepA, `"n": `+modelJSON(140000, "")), func(t *testing.T, e *SettingsEditor) { addModel(t, e, "n") },
			"Model n was added by another program. Yours was dropped.", modelsJSON("a", keepA, `"n": `+modelJSON(140000, "")), `{}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newSaveFixture(t, c.start, `{}`)
			c.edit(t, f.e)
			overwrite(t, f.globalPath, c.disk)
			text := saveAndReload(t, f.e)
			if !strings.Contains(text, c.note) || (c.note == "") != !strings.Contains(text, "dropped") {
				t.Errorf("want note %q in:\n%s", c.note, text)
			}
			for tab, want := range []string{c.want, c.wantProject} {
				if got := rawJSON(f.e.pending(tab)); !jsonEqual(got, json.RawMessage(want)) {
					t.Errorf("tab %d:\n got %s\nwant %s", tab, got, want)
				}
			}
		})
	}
}

func manyChanges(t *testing.T, n int) *saveFixture {
	t.Helper()
	var models []string
	for i := range n {
		models = append(models, fmt.Sprintf(`"m%02d": `, i)+modelJSON(200000, ""))
	}
	f := newSaveFixture(t, modelsJSON("m00", append(models, diskB)...), `{}`)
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

func TestDroppedEditsAreShownInEveryWindow(t *testing.T) {
	const note = "Model b was changed by another program. Your rename was dropped."
	eachDialogFrame(t, func(t *testing.T, m *Model) {
		f := manyChanges(t, 30)
		renameToC(t, f.e)
		data, err := os.ReadFile(f.globalPath)
		if err != nil {
			t.Fatal(err)
		}
		overwrite(t, f.globalPath, strings.Replace(string(data), diskB, diskBKey, 1))
		saveAndReload(t, f.e)
		m.activeModal = f.e
	}, note, "[ Save ]", "more ")
}

func TestReloadThatDropsEverythingStillSaysSo(t *testing.T) {
	f := newSaveFixture(t, modelsJSON("a", keepA, diskB), `{}`)
	renameToC(t, f.e)
	overwrite(t, f.globalPath, modelsJSON("a", keepA, diskBKey))
	saveAndReload(t, f.e)
	if f.e.screen != screenSave || f.e.dirty(tabGlobal) {
		t.Errorf("screen %d, dirty %v", f.e.screen, f.e.dirty(tabGlobal))
	}
}

func TestSaveOverAnUnreadableFile(t *testing.T) {
	f := newSaveFixture(t, modelA, `{}`)
	setField(t, f.e, "contextWarnPct", "0.5")
	if err := os.Remove(f.projectPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.projectPath, 0o700); err != nil {
		t.Fatal(err)
	}
	f.e.HandleInput(ctrlS)
	f.e.HandleInput(seKey(tea.KeyEnter))
	text := strings.Join(strings.Fields(strings.Join(editorLines(f.e, 200), " ")), " ")
	for _, want := range []string{"Nothing was saved", "the project file cannot be read", "Press r to reload"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if readFile(f.globalPath) != modelA {
		t.Error("the global file was written")
	}
}
