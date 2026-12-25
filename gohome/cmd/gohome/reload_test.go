package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func reloadModel(n string) string {
	return `{"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "small", "contextWindow": 200000, "maxTokens": ` + n + `}`
}

func reloadSetup(t *testing.T, body string) (string, config.Settings, *agent.SessionState, func(config.Settings, string) (config.ModelConfig, error)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	writeReload(t, path, body)
	s, err := config.Load(path, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	settings := s.WithDefaults()
	state := agent.NewSessionState(session.NewSession("s", t.TempDir(), "", ""), nil, nil)
	if _, err := activateModel(state, settings, "a"); err != nil {
		t.Fatalf("activateModel: %v", err)
	}
	activate := func(s config.Settings, name string) (config.ModelConfig, error) {
		return activateModel(state, s, name)
	}
	return path, settings, state, activate
}

func writeReload(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReloadAppliesModelChange(t *testing.T) {
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("2000")+`}}`)

	r, s, err := reloadSettings(state, old, old, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if r.Model == nil || r.Model.ConfigName != "a" || r.Model.ModelName != "small" || r.Model.ContextWindow != 200000 {
		t.Errorf("Model = %+v", r.Model)
	}
	if ms := state.ModelSettings(); ms.MaxTokens != 2000 {
		t.Errorf("MaxTokens = %d, want 2000", ms.MaxTokens)
	}
	if len(r.Restart) != 0 {
		t.Errorf("Restart = %v, want none", r.Restart)
	}
	if s.ModelConfig["a"].MaxTokens != 2000 || !reflect.DeepEqual(s, r.Settings) {
		t.Errorf("settings = %+v", s)
	}
}

func TestReloadRestartList(t *testing.T) {
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": "a", "shellTimeoutMs": 5000, "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	client, _ := state.ClientAndModel()

	r, _, err := reloadSettings(state, old, old, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if !reflect.DeepEqual(r.Restart, []string{"shellTimeoutMs"}) {
		t.Errorf("Restart = %v, want [shellTimeoutMs]", r.Restart)
	}
	if r.Model != nil {
		t.Errorf("Model = %+v, want nil", r.Model)
	}
	if c, _ := state.ClientAndModel(); c != client {
		t.Error("client was rebuilt")
	}
}

func TestReloadUnchangedNoRestart(t *testing.T) {
	body := `{"defaultModel": "a", "modelConfig": {"a": ` + reloadModel("1000") + `}}`
	path, _, state, activate := reloadSetup(t, body)
	raw, err := config.Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := reloadSettings(state, raw, raw, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if len(r.Restart) != 0 || r.Model != nil || r.Notice != "" || r.Changed {
		t.Errorf("reloaded = %+v, want no changes", r)
	}
}

func TestReloadRetryRebuilds(t *testing.T) {
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": "a", "retry": {"maxRetries": 1}, "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	r, _, err := reloadSettings(state, old, old, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if r.Model == nil {
		t.Error("Model = nil, want the client rebuilt after a retry change")
	}
}

func TestReloadActiveRemoved(t *testing.T) {
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": "b", "modelConfig": {"b": `+reloadModel("1000")+`}}`)
	client, _ := state.ClientAndModel()

	r, s, err := reloadSettings(state, old, old, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if !strings.Contains(r.Notice, "was removed from settings") || !strings.Contains(r.Notice, `"a"`) {
		t.Errorf("Notice = %q", r.Notice)
	}
	if r.Model != nil {
		t.Errorf("Model = %+v, want nil", r.Model)
	}
	if c, ms := state.ClientAndModel(); c != client || ms.ConfigName != "a" {
		t.Errorf("state changed: config %q", ms.ConfigName)
	}
	if _, ok := s.ModelConfig["b"]; !ok {
		t.Error("new settings lack model b")
	}
}

func TestReloadLoadError(t *testing.T) {
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": `)
	if _, s, err := reloadSettings(state, old, old, path, "", activate); err == nil {
		t.Error("err = nil, want a load error")
	} else if !reflect.DeepEqual(s, old) {
		t.Error("settings changed on error")
	}
}

func TestReloadActivateFails(t *testing.T) {
	t.Setenv("GOHOME_TEST_UNSET_KEY", "")
	path, old, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+reloadModel("1000")+`}}`)
	writeReload(t, path, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "small", "contextWindow": 200000, "apiKeyEnv": "GOHOME_TEST_UNSET_KEY"}}}`)
	client, _ := state.ClientAndModel()
	r, s, err := reloadSettings(state, old, old, path, "", activate)
	if err != nil {
		t.Fatalf("reloadSettings: %v", err)
	}
	if r.Model != nil || !strings.Contains(r.Notice, `Model "a" keeps its old settings`) || !strings.Contains(r.Notice, "GOHOME_TEST_UNSET_KEY") {
		t.Errorf("reloaded = %+v", r)
	}
	if c, _ := state.ClientAndModel(); c != client {
		t.Error("client changed")
	}
	if s.ModelConfig["a"].APIKeyEnv != "GOHOME_TEST_UNSET_KEY" {
		t.Error("new settings not returned")
	}
}

func TestReloadRestartAgainstStartup(t *testing.T) {
	m := reloadModel("1000")
	path, base, state, activate := reloadSetup(t, `{"defaultModel": "a", "modelConfig": {"a": `+m+`}}`)

	writeReload(t, path, `{"defaultModel": "a", "shellTimeoutMs": 5000, "modelConfig": {"a": `+m+`}}`)
	r, s1, err := reloadSettings(state, base, base, path, "", activate)
	if err != nil || !reflect.DeepEqual(r.Restart, []string{"shellTimeoutMs"}) || !r.Changed {
		t.Fatalf("first save: %+v, %v", r, err)
	}

	writeReload(t, path, `{"defaultModel": "a", "shellTimeoutMs": 5000, "contextWarnPct": 0.5, "modelConfig": {"a": `+m+`}}`)
	r, s2, err := reloadSettings(state, base, s1, path, "", activate)
	if err != nil || !reflect.DeepEqual(r.Restart, []string{"shellTimeoutMs"}) || !r.Changed {
		t.Errorf("live save: %+v, %v", r, err)
	}

	writeReload(t, path, `{"defaultModel": "a", "contextWarnPct": 0.5, "modelConfig": {"a": `+m+`}}`)
	r, _, err = reloadSettings(state, base, s2, path, "", activate)
	if err != nil || len(r.Restart) != 0 || !r.Changed {
		t.Errorf("revert: %+v, %v", r, err)
	}
}

type countClassifier struct{ calls int }

func (c *countClassifier) Classify(context.Context, string, json.RawMessage) (guard.Verdict, error) {
	c.calls++
	return guard.Verdict{}, nil
}

func TestReloadClassifier(t *testing.T) {
	keys := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys <- r.Header.Get("Authorization")
		http.Error(w, "no", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GOHOME_TEST_UNSET_KEY", "")

	entry := func(extra string) string {
		return `{"wire": "openai", "baseURL": "` + srv.URL + `", "modelName": "small", "contextWindow": 200000` + extra + `}`
	}
	withModels := func(models, rest string) string {
		return `{"defaultModel": "a"` + rest + `, "modelConfig": {"a": ` + entry(`, "apiKey": "main"`) + models + `}}`
	}
	fast := func(key, rest string) string {
		return withModels(`, "fast": `+entry(`, "apiKey": "`+key+`"`), rest)
	}
	const auto = `, "autoMode": {"model": "fast"}`
	cases := []struct {
		name, before, after string
		wantKey             string
		wantNotice          string
		kept                bool
	}{
		{name: "key changed", before: fast("old", auto), after: fast("new", auto), wantKey: "Bearer new"},
		{name: "only retry changed", before: fast("old", auto), after: fast("old", auto+`, "retry": {"baseMs": 5}`), wantKey: "Bearer old"},
		{name: "nothing changed", before: fast("old", auto), after: fast("old", auto), kept: true},
		{name: "autoMode waits for a restart", before: fast("old", auto), after: fast("new", ``), wantKey: "Bearer new"},
		{name: "model removed", before: fast("old", auto), after: withModels(``, ``), kept: true},
		{name: "rebuild fails", before: fast("old", auto),
			after:      withModels(`, "fast": `+entry(`, "apiKeyEnv": "GOHOME_TEST_UNSET_KEY"`), auto),
			wantNotice: "GOHOME_TEST_UNSET_KEY"},
		{name: "active model", before: fast("old", ``), after: fast("new", ``), kept: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path, base, state, _ := reloadSetup(t, c.before)
			fe := &askFrontend{}
			wl := guard.LoadWhitelist(filepath.Join(t.TempDir(), "none.json"), "")
			g := guard.NewGuard(wl, fe, nil)
			start := &countClassifier{}
			g.SetClassifier(start)
			g.SetAuto(true)
			writeReload(t, path, c.after)
			s, err := config.Load(path, "")
			if err != nil {
				t.Fatal(err)
			}
			notice := reloadClassifier(g, state, t.TempDir(), base, base, s)
			if (notice == "") != (c.wantNotice == "") || !strings.Contains(notice, c.wantNotice) {
				t.Errorf("notice = %q, want %q in it", notice, c.wantNotice)
			}
			if _, err := g.Check(t.Context(), "s", "shell", json.RawMessage(`{"command": "make"}`)); err != nil || len(fe.reqs) != 1 {
				t.Errorf("%d prompts, err %v; want one prompt", len(fe.reqs), err)
			}
			got := ""
			select {
			case got = <-keys:
			default:
			}
			if got != c.wantKey {
				t.Errorf("classifier key = %q, want %q", got, c.wantKey)
			}
			if kept := start.calls == 1; kept != c.kept {
				t.Errorf("classifier kept = %v, want %v", kept, c.kept)
			}
		})
	}
}
