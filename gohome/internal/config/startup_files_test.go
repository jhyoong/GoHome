package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ab = `"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}, "b": `

func TestDiagnoseStartup_ModelThatCannotWork(t *testing.T) {
	entry := func(fields string) string {
		return `{"modelConfig": {"a": {"contextWindow": 8000` + fields + `}}, "defaultModel": "a"}`
	}
	cases := []struct {
		name            string
		global, project string
		flag            string
		wantErr         string
		wantBroken      bool
	}{
		{"unknown wire", entry(`, "wire": "opnai", "baseURL": "http://x", "modelName": "m"`), ``, "", `unknown wire "opnai"`, true},
		{"no wire", entry(`, "baseURL": "http://x", "modelName": "m"`), ``, "", "wire is required", true},
		{"no baseURL", entry(`, "wire": "openai", "modelName": "m"`), ``, "", "baseURL is required", true},
		{"no modelName", entry(`, "wire": "openai", "baseURL": "http://x"`), ``, "", "modelName is required", true},
		{"blank modelName", entry(`, "wire": "openai", "baseURL": "http://x", "modelName": " "`), ``, "", "modelName", true},
		{"unused config is unfinished", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a"}`, ``, "", "", false},
		{"flag picks the unfinished config", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a"}`, ``, "b", "wire is required", false},
		{"classifier config is unfinished", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a", "autoMode": {"model": "b"}}`, ``, "", "wire is required", true},
		{"project finishes the global config", entry(`, "wire": "openai", "modelName": "m"`),
			`{"modelConfig": {"a": {"baseURL": "http://p"}}}`, "", "", false},
		{"a part of a config in the project is not a fault", entry(`, "wire": "opnai", "baseURL": "http://x", "modelName": "m"`),
			`{"modelConfig": {"a": {"contextWindow": 9000}}}`, "", `unknown wire "opnai"`, true},
		{"wrong wire in the project", `{` + goodModel + `}`,
			`{"modelConfig": {"a": {"wire": "opnai", "contextWindow": 8000}}}`, "", `unknown wire "opnai"`, false},
		{"flag typo when the project finishes the global config", entry(`, "modelName": "m"`),
			`{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://p", "contextWindow": 9000}}}`, "typo", `"typo" not found`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			_, broken, err := DiagnoseStartup(g, p, c.flag)
			if broken != c.wantBroken {
				t.Errorf("broken = %v, want %v", broken, c.wantBroken)
			}
			switch {
			case c.wantErr == "" && err != nil:
				t.Errorf("err = %v, want none", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Errorf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestEmptyFileIsNoSettings(t *testing.T) {
	for _, body := range []string{"", " \n", "null", "{}"} {
		p := writeRaw(t, t.TempDir(), "settings.json", body)
		for _, paths := range [][2]string{{p, ""}, {"", p}} {
			s, err := Load(paths[0], paths[1])
			if err != nil || len(s.ModelConfig) != 0 || !s.AutoCompact {
				t.Errorf("Load(%q): %+v, %v", body, s, err)
			}
		}
		if o, err := ReadObject(p); err != nil || o == nil {
			t.Errorf("ReadObject(%q): %v, %v", body, o, err)
		}
	}
}

func TestErrorNamesTheFile(t *testing.T) {
	const global, project, both = "global.json", "project.json", "global.json and project.json"
	model := func(fields string) string { return `{"modelConfig": {"a": {` + fields + `}}}` }
	const connection = `"wire": "openai", "baseURL": "http://x", "modelName": "m"`
	cases := []struct {
		name            string
		global, project string
		file            string
		wantErr         string
	}{
		{"retry in global", `{"retry": {"maxRetries": -5}}`, `{"shellTimeoutMs": 5}`, global, "retry: maxRetries -5"},
		{"retry in project", `{"retry": {"maxRetries": 5}}`, `{"retry": {"maxRetries": -5}}`, project, "retry: maxRetries -5"},
		{"top level retry is not a model fault", `{"retry": {"maxRetries": -5}, ` + goodModel + `}`, `{}`, global, "retry: maxRetries -5"},
		{"field check", `{"shellTimeoutMs": 5}`, `{"shellTimeoutMs": -5}`, project, "shellTimeoutMs: must be 1 or more"},
		{"pair over both files", `{"contextWarnPct": 0.9}`, `{"contextCritPct": 0.5}`, both, "contextWarnPct: must be below"},
		{"model retry", `{"retry": {"maxDelayMs": 1000}, ` + goodModel + `}`, `{"modelConfig": {"a": {"retry": {"baseMs": 2000}}}}`,
			project, `model config "a" retry: maxDelayMs 1000 is less than baseMs 2000`},
		{"missing in one file", model(connection), `{}`, global, "contextWindow is required"},
		{"missing in both files", model(connection), model(`"maxTokens": 5`), both, "contextWindow is required"},
		{"missing baseURL", `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "contextWindow": 1}}}`, model(`"modelName": "m"`),
			both, "baseURL is required"},
		{"wire in project", `{` + goodModel + `}`, model(`"wire": "opnai"`), project, `unknown wire "opnai"`},
		{"thinking in global", `{"defaultModel": "a", ` + `"modelConfig": {"a": {` + connection + `, "contextWindow": 1, "thinking": "x"}}}`, model(`"maxTokens": 5`),
			global, "unknown thinking value"},
		{"autoMode.model", `{` + goodModel + `}`, `{"autoMode": {"model": "typo"}}`, project, `autoMode.model "typo"`},
		{"autoCompactMode", `{"autoCompactMode": "x"}`, `{}`, global, "autoCompactMode"},
		{"default model", `{` + goodModel + `}`, `{"defaultModel": "typo"}`, project, `model config "typo" not found`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			_, _, err := DiagnoseStartup(g, p, "")
			want := strings.NewReplacer(global, g, project, p).Replace(c.file) + ": "
			if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v\nwant %s...%s", err, want, c.wantErr)
			}
		})
	}
}

func TestLaterErrorsNameTheFile(t *testing.T) {
	g, p := writeLayers(t, `{`+goodModel+`}`,
		`{"modelConfig": {"a": {"apiKeyEnv": "GOHOME_TEST_UNSET_1F3B"}}, "webSearch": {"baseURL": "http://s"}}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	s = s.WithDefaults()
	if _, err := s.ModelAPIKey("a"); err == nil || !strings.HasPrefix(err.Error(), p+": ") {
		t.Errorf("ModelAPIKey: %v, want it to name %s", err, p)
	}
	if err := s.CheckWebSearch(); err == nil || !strings.HasPrefix(err.Error(), p+": ") {
		t.Errorf("CheckWebSearch: %v, want it to name %s", err, p)
	}
}

func TestReadError_NamesPathOnce(t *testing.T) {
	bad := writeRaw(t, t.TempDir(), "settings.json", `{bad`)
	_, err := Load(bad, filepath.Join(os.TempDir(), "none.json"))
	if err == nil || strings.Count(err.Error(), bad) != 1 {
		t.Errorf("err = %v, want the path once", err)
	}
}
