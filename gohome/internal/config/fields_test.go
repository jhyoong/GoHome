package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// leafPaths lists the JSON paths of the leaves of t. It stops at maps,
// slices and SystemPromptConfig.
func leafPaths(t reflect.Type, prefix []string, skip map[string]bool, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
		if name == "" || name == "-" || (len(prefix) == 0 && skip[name]) {
			continue
		}
		path := append(append([]string{}, prefix...), name)
		ft := sf.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct && ft != reflect.TypeFor[SystemPromptConfig]() {
			leafPaths(ft, path, skip, out)
			continue
		}
		*out = append(*out, strings.Join(path, "."))
	}
}

func TestFieldTableCoversSettings(t *testing.T) {
	for _, c := range []struct {
		name   string
		typ    reflect.Type
		skip   map[string]bool
		fields []Field
	}{
		{"settings", reflect.TypeFor[Settings](), map[string]bool{"modelConfig": true}, SettingsFields()},
		{"model", reflect.TypeFor[ModelConfig](), nil, ModelFields()},
	} {
		var want []string
		leafPaths(c.typ, nil, c.skip, &want)
		have := map[string]int{}
		for _, f := range c.fields {
			have[strings.Join(f.Path, ".")]++
		}
		for _, p := range want {
			if have[p] != 1 {
				t.Errorf("%s: path %s has %d fields, want 1", c.name, p, have[p])
			}
			delete(have, p)
		}
		for p := range have {
			t.Errorf("%s: field %s matches no setting", c.name, p)
		}
	}
}

func find(t *testing.T, fs []Field, label string) Field {
	t.Helper()
	for _, f := range fs {
		if f.Label == label {
			return f
		}
	}
	t.Fatalf("no field %s", label)
	return Field{}
}

func TestFieldParse(t *testing.T) {
	if _, err := (Field{Kind: FieldInt}).Parse("12a"); err == nil {
		t.Error("int 12a: want error")
	}
	if v, err := (Field{Kind: FieldFloat}).Parse("0.75"); err != nil || string(v) != "0.75" {
		t.Errorf("float: %s %v", v, err)
	}
	if v, err := (Field{Kind: FieldBool}).Parse("on"); err != nil || string(v) != "true" {
		t.Errorf("bool: %s %v", v, err)
	}
	if _, err := (Field{Kind: FieldChoice, Choices: []string{"a"}}).Parse("b"); err == nil {
		t.Error("choice b: want error")
	}
}

func TestFieldChecks(t *testing.T) {
	sf := SettingsFields()
	warn := find(t, sf, "contextWarnPct")
	err := warn.Check(json.RawMessage("0.95"), Settings{ContextCritPct: 0.90}, "")
	if err == nil || err.Error() != "must be below contextCritPct (0.90)" {
		t.Errorf("warn: %v", err)
	}
	crit := find(t, sf, "contextCritPct")
	err = crit.Check(json.RawMessage("0.7"), Settings{ContextWarnPct: 0.80}, "")
	if err == nil || err.Error() != "must be above contextWarnPct (0.80)" {
		t.Errorf("crit: %v", err)
	}
	maxDelay := find(t, sf, "retry.maxDelayMs")
	s := Settings{Retry: &RetryConfig{BaseMs: 250}}
	if err := maxDelay.Check(json.RawMessage("100"), s, ""); err == nil {
		t.Error("maxDelayMs 100 below baseMs 250: want error")
	}
	if err := maxDelay.Check(json.RawMessage("500"), s, ""); err != nil {
		t.Errorf("maxDelayMs 500: %v", err)
	}

	budget := find(t, ModelFields(), "thinkingBudget")
	ms := Settings{ModelConfig: map[string]ModelConfig{"m": {Wire: WireAnthropic, Thinking: "budget", ThinkingBudget: 500}}}
	err = budget.Check(json.RawMessage("500"), ms, "m")
	if err == nil || !strings.Contains(err.Error(), "below the minimum of 1024") {
		t.Errorf("budget: %v", err)
	}
}

func TestFieldWarn(t *testing.T) {
	mf := ModelFields()
	none := func(string) string { return "" }
	w := find(t, mf, "apiKeyEnv").Warn(json.RawMessage(`"LOCAL_KEY"`), Settings{}, "m", none)
	if w != "not set in this environment" {
		t.Errorf("apiKeyEnv: %q", w)
	}
	w = find(t, mf, "contextWindow").Warn(json.RawMessage("32768"), Settings{}, "m", none)
	if !strings.Contains(w, "128k") {
		t.Errorf("contextWindow: %q", w)
	}
}

func TestApplies(t *testing.T) {
	f := find(t, SettingsFields(), "autoCompactLeftover")
	ok, why := f.Applies(Settings{AutoCompact: true, AutoCompactMode: CompactModePercentage}, "")
	if ok || why != "only used in leftover mode" {
		t.Errorf("got %v %q", ok, why)
	}
	if ok, _ := f.Applies(Settings{AutoCompactMode: CompactModeLeftover}, ""); !ok {
		t.Error("leftover mode: want applies")
	}
}

func TestFormat(t *testing.T) {
	mf := ModelFields()
	if got := find(t, mf, "apiKey").Format(json.RawMessage(`"sk-secret"`)); got != "••••••" {
		t.Errorf("secret: %q", got)
	}
	if got := find(t, mf, "headers").Format(json.RawMessage(`{"a":"b","c":"d"}`)); got != "2 set" {
		t.Errorf("headers: %q", got)
	}
	if got := find(t, SettingsFields(), "systemPrompt").Format(json.RawMessage(`{"append":"x"}`)); got != "append" {
		t.Errorf("systemPrompt: %q", got)
	}
}

func TestRestartChanges(t *testing.T) {
	old := Settings{ShellTimeoutMs: 1000, ContextWarnPct: 0.7}
	nw := Settings{ShellTimeoutMs: 2000, ContextWarnPct: 0.8}
	got := RestartChanges(old, nw)
	if len(got) != 1 || got[0] != "shellTimeoutMs" {
		t.Errorf("got %v", got)
	}
}
