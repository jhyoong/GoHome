package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeRaw(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func writeLayers(t *testing.T, global, project string) (g, p string) {
	t.Helper()
	dir := t.TempDir()
	if global != "" {
		g = writeRaw(t, dir, "global.json", global)
	}
	if project != "" {
		p = writeRaw(t, dir, "project.json", project)
	}
	return g, p
}

func intp(n int) *int       { return &n }
func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }

const fastModel = `{"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 1000}`

func modelWith(wire, extra string) string {
	return fmt.Sprintf(`{"modelConfig": {"m": {"wire": %q, "baseURL": "http://x", "modelName": "m", "contextWindow": 1000%s}}}`, wire, extra)
}

func mc(baseURL, modelName string, window int, wire Wire) ModelConfig {
	return ModelConfig{Wire: wire, BaseURL: baseURL, ModelName: modelName, ContextWindow: window}
}

const everyKeyJSON = `{"modelConfig": {"m": {"wire": "openai", "baseURL": "http://x", "apiKey": "k", "apiKeyEnv": "E",
				"modelName": "mn", "contextWindow": 1000, "maxTokens": 2, "maxTokensField": "max_completion_tokens",
				"promptCache": true, "thinking": "on", "thinkingBudget": 3, "reasoningEffort": "high",
				"chatTemplateEnableThinking": true, "headers": {"H": "v"},
				"retry": {"mode": "fixed", "maxRetries": 4, "baseMs": 5, "maxDelayMs": 6},
				"headerTimeoutMs": 7, "idleTimeoutMs": 8}},
			  "defaultModel": "m",
			  "systemPrompt": {"identity": "i", "tools": "t", "style": "s", "environment": false, "append": "a"},
			  "shellTimeoutMs": 9, "maxShellTimeoutMs": 10, "shellAllowCdOutsideProject": true,
			  "contextWarnPct": 0.5, "contextCritPct": 0.6, "renderThrottleMs": 11,
			  "retry": {"mode": "exponential", "maxRetries": 12, "baseMs": 13, "maxDelayMs": 14},
			  "autoCompact": true, "autoCompactMode": "leftover", "autoCompactPct": 0.7, "autoCompactLeftover": 15,
			  "autoCompactPrompt": "p", "cacheSudoPassword": true,
			  "webSearch": {"backend": "searxng", "baseURL": "http://s", "maxResults": 16, "fetchMaxBytes": 17},
			  "autoMode": {"model": "m", "maxClassifierRetries": 18, "maxTokens": 19, "timeoutMs": 20},
			  "theme": {"selection": "sel", "inlineCodeHighlights": "ich"},
			  "skills": {"enabled": false, "reattachOnCompact": true, "disabled": ["d"]}}`

func TestLoad_Merge(t *testing.T) {
	cases := []struct {
		name            string
		global, project string
		want            func(s *Settings)
	}{
		{"two empty files", `{}`, `{}`, func(s *Settings) {}},
		{"model configs merge by name, project wins on shared",
			`{"modelConfig": {
				"shared": {"wire": "anthropic", "baseURL": "http://global", "modelName": "g", "contextWindow": 8000},
				"only-global": {"wire": "openai", "baseURL": "http://og", "modelName": "og", "contextWindow": 8000}},
			  "defaultModel": "shared"}`,
			`{"modelConfig": {
				"shared": {"wire": "openai", "baseURL": "http://project", "modelName": "p", "contextWindow": 8000},
				"only-project": {"wire": "anthropic", "baseURL": "http://op", "modelName": "op", "contextWindow": 8000}},
			  "defaultModel": "shared"}`,
			func(s *Settings) {
				s.DefaultModel = "shared"
				s.ModelConfig = map[string]ModelConfig{
					"shared":       mc("http://project", "p", 8000, WireOpenAI),
					"only-global":  mc("http://og", "og", 8000, WireOpenAI),
					"only-project": mc("http://op", "op", 8000, WireAnthropic),
				}
			}},
		{"model config merges field by field",
			`{"modelConfig": {
				"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m", "apiKeyEnv": "K", "contextWindow": 32000,
				      "headers": {"X-One": "1", "X-Two": "2"}},
				"b": {"wire": "anthropic", "baseURL": "http://b", "modelName": "mb", "contextWindow": 8000}}}`,
			`{"modelConfig": {
				"a": {"baseURL": "http://p", "headers": {"X-Two": "two"}},
				"c": {"wire": "openai", "baseURL": "http://c", "modelName": "mc", "contextWindow": 8000}}}`,
			func(s *Settings) {
				s.ModelConfig = map[string]ModelConfig{
					"a": {Wire: WireOpenAI, BaseURL: "http://p", ModelName: "m", APIKeyEnv: "K", ContextWindow: 32000,
						Headers: map[string]string{"X-One": "1", "X-Two": "two"}},
					"b": mc("http://b", "mb", 8000, WireAnthropic),
					"c": mc("http://c", "mc", 8000, WireOpenAI),
				}
			}},
		{"project supplies the contextWindow the global entry lacks",
			`{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m"}}}`,
			`{"modelConfig": {"a": {"contextWindow": 16000}}}`,
			func(s *Settings) {
				s.ModelConfig = map[string]ModelConfig{"a": mc("http://g", "m", 16000, WireOpenAI)}
			}},
		{"model maxTokens and thinkingBudget load",
			`{"modelConfig": {"main": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m",
				"maxTokens": 8192, "thinkingBudget": 4096, "contextWindow": 32000}}, "defaultModel": "main"}`,
			`{}`,
			func(s *Settings) {
				s.DefaultModel = "main"
				e := mc("http://x", "m", 32000, WireAnthropic)
				e.MaxTokens, e.ThinkingBudget = 8192, 4096
				s.ModelConfig = map[string]ModelConfig{"main": e}
			}},
		{"model timeouts load, 0 means default",
			modelWith("openai", `, "headerTimeoutMs": 0, "idleTimeoutMs": 900000`), `{}`,
			func(s *Settings) {
				e := mc("http://x", "m", 1000, WireOpenAI)
				e.IdleTimeoutMs = 900000
				s.ModelConfig = map[string]ModelConfig{"m": e}
			}},
		{"chatTemplateEnableThinking loads on the openai wire",
			modelWith("openai", `, "chatTemplateEnableThinking": true`), `{}`,
			func(s *Settings) {
				e := mc("http://x", "m", 1000, WireOpenAI)
				e.ChatTemplateEnableThinking = true
				s.ModelConfig = map[string]ModelConfig{"m": e}
			}},
		{"project default model wins", `{"defaultModel": "global-default"}`, `{"defaultModel": "project-default"}`,
			func(s *Settings) { s.DefaultModel = "project-default" }},
		{"global default model kept when project does not set it", `{"defaultModel": "global-default"}`, `{}`,
			func(s *Settings) { s.DefaultModel = "global-default" }},
		{"project scalars override, unset ones keep global",
			`{"shellTimeoutMs": 60000, "contextWarnPct": 0.7, "contextCritPct": 0.9, "renderThrottleMs": 50}`,
			`{"shellTimeoutMs": 90000, "renderThrottleMs": 100}`,
			func(s *Settings) {
				s.ShellTimeoutMs, s.ContextWarnPct, s.ContextCritPct, s.RenderThrottleMs = 90000, 0.7, 0.9, 100
			}},
		{"project zero and empty values override",
			`{"defaultModel": "a", "autoCompactPrompt": "custom", "shellTimeoutMs": 5000, "autoCompactPct": 0.9, "cacheSudoPassword": true}`,
			`{"autoCompactPrompt": "", "shellTimeoutMs": 0, "autoCompactPct": 0, "cacheSudoPassword": false}`,
			func(s *Settings) { s.DefaultModel = "a" }},
		{"project null values are not set",
			`{"defaultModel": "a", "webSearch": {"backend": "searxng", "baseURL": "http://s"}}`,
			`{"defaultModel": null, "webSearch": null, "modelConfig": null}`,
			func(s *Settings) {
				s.DefaultModel = "a"
				s.WebSearch = &WebSearchConfig{Backend: "searxng", BaseURL: "http://s"}
			}},
		{"autoCompact fields merge",
			`{"autoCompact": true, "autoCompactMode": "percentage", "autoCompactPct": 0.85}`,
			`{"autoCompactMode": "leftover", "autoCompactLeftover": 64000, "autoCompactPrompt": "custom prompt"}`,
			func(s *Settings) {
				s.AutoCompactMode, s.AutoCompactPct = CompactModeLeftover, 0.85
				s.AutoCompactLeftover, s.AutoCompactPrompt = 64000, "custom prompt"
			}},
		{"autoCompact numbers kept when project is empty",
			`{"autoCompactPct": 0.9, "autoCompactLeftover": 16000}`, `{}`,
			func(s *Settings) { s.AutoCompactPct, s.AutoCompactLeftover = 0.9, 16000 }},
		{"autoCompact can be turned off by the global file", `{"autoCompact": false}`, `{}`,
			func(s *Settings) { s.AutoCompact = false }},
		{"project false overrides global true",
			`{"autoCompact": true, "cacheSudoPassword": true, "shellAllowCdOutsideProject": true}`,
			`{"autoCompact": false, "cacheSudoPassword": false, "shellAllowCdOutsideProject": false}`,
			func(s *Settings) { s.AutoCompact = false }},
		{"global true survives an empty project",
			`{"autoCompact": true, "cacheSudoPassword": true, "shellAllowCdOutsideProject": true}`, `{}`,
			func(s *Settings) { s.CacheSudoPassword, s.ShellAllowCdOutsideProject = true, true }},
		{"cacheSudoPassword on in project", `{}`, `{"cacheSudoPassword": true}`,
			func(s *Settings) { s.CacheSudoPassword = true }},
		{"autoCompactMode percentage", `{"autoCompactMode": "percentage"}`, `{}`,
			func(s *Settings) { s.AutoCompactMode = CompactModePercentage }},
		{"autoCompactMode empty", `{"autoCompactMode": ""}`, `{}`, func(s *Settings) {}},
		{"unknown legacy key is ignored", `{"defaultModel": "x", "autoCompactTargetPct": 0.5}`, `{}`,
			func(s *Settings) { s.DefaultModel = "x" }},
		{"retry merges field by field",
			`{"retry": {"mode": "fixed", "maxRetries": 5, "baseMs": 1000}}`, `{"retry": {"maxRetries": -1}}`,
			func(s *Settings) { s.Retry = &RetryConfig{Mode: RetryModeFixed, MaxRetries: intp(-1), BaseMs: 1000} }},
		{"retry fixed with long base",
			`{"retry": {"mode": "fixed", "baseMs": 60000}}`, `{}`,
			func(s *Settings) { s.Retry = &RetryConfig{Mode: RetryModeFixed, BaseMs: 60000} }},
		{"retry exponential with minimum delays",
			`{"retry": {"mode": "exponential", "maxRetries": -1, "baseMs": 1, "maxDelayMs": 1}}`, `{}`,
			func(s *Settings) {
				s.Retry = &RetryConfig{Mode: RetryModeExponential, MaxRetries: intp(-1), BaseMs: 1, MaxDelayMs: 1}
			}},
		{"zero retries are valid",
			`{"retry": {"maxRetries": 0}, "autoMode": {"maxClassifierRetries": 0}}`, `{}`,
			func(s *Settings) {
				s.Retry = &RetryConfig{MaxRetries: intp(0)}
				s.AutoMode = &AutoModeConfig{MaxClassifierRetries: intp(0)}
			}},
		{"webSearch merges field by field",
			`{"webSearch": {"backend": "searxng", "baseURL": "http://10.0.0.1:8080", "maxResults": 3}}`,
			`{"webSearch": {"backend": "searxng", "baseURL": "http://10.0.0.2:8080"}}`,
			func(s *Settings) {
				s.WebSearch = &WebSearchConfig{Backend: "searxng", BaseURL: "http://10.0.0.2:8080", MaxResults: 3}
			}},
		{"autoMode from the global file only", `{"modelConfig": {"fast": ` + fastModel + `}, "autoMode": {"model": "fast"}}`, `{}`,
			func(s *Settings) {
				s.ModelConfig["fast"] = mc("http://x", "m", 1000, WireOpenAI)
				s.AutoMode = &AutoModeConfig{Model: "fast"}
			}},
		{"project autoMode overrides global",
			`{"modelConfig": {"fast": ` + fastModel + `, "local": ` + fastModel + `}, "autoMode": {"model": "fast"}}`, `{"autoMode": {"model": "local"}}`,
			func(s *Settings) {
				s.ModelConfig["fast"] = mc("http://x", "m", 1000, WireOpenAI)
				s.ModelConfig["local"] = mc("http://x", "m", 1000, WireOpenAI)
				s.AutoMode = &AutoModeConfig{Model: "local"}
			}},
		{"autoMode limits load",
			`{"autoMode": {"maxTokens": 4096, "timeoutMs": 120000}}`, `{}`,
			func(s *Settings) { s.AutoMode = &AutoModeConfig{MaxTokens: 4096, TimeoutMs: 120000} }},
		{"theme overrides per key",
			`{"theme": {"selection": "plum", "inlineCodeHighlights": "teal"}}`, `{"theme": {"selection": "#112233"}}`,
			func(s *Settings) { s.Theme = ThemeConfig{Selection: "#112233", InlineCodeHighlights: "teal"} }},
		{"empty project systemPrompt field removes the section",
			`{"systemPrompt": {"style": "x"}}`, `{"systemPrompt": {"style": ""}}`,
			func(s *Settings) { s.SystemPrompt = &SystemPromptConfig{Style: strp("")} }},
		{"null project systemPrompt keeps the global one",
			`{"systemPrompt": {"append": "g"}}`, `{"systemPrompt": null}`,
			func(s *Settings) { s.SystemPrompt = &SystemPromptConfig{Append: strp("g")} }},
		{"systemPrompt merges field by field",
			`{"systemPrompt": {"append": "g", "environment": false}}`, `{"systemPrompt": {"identity": "p"}}`,
			func(s *Settings) {
				s.SystemPrompt = &SystemPromptConfig{Identity: strp("p"), Append: strp("g"), Environment: boolp(false)}
			}},
		{"skills merge field by field",
			`{"skills": {"enabled": false, "disabled": ["a"]}}`, `{"skills": {"reattachOnCompact": true}}`,
			func(s *Settings) {
				s.Skills = &SkillsConfig{Enabled: boolp(false), ReattachOnCompact: boolp(true), Disabled: []string{"a"}}
			}},
		{"project skills.disabled replaces the list",
			`{"skills": {"disabled": ["a"]}}`, `{"skills": {"disabled": ["b"]}}`,
			func(s *Settings) { s.Skills = &SkillsConfig{Disabled: []string{"b"}} }},
		{"every key decodes",
			everyKeyJSON,
			`{}`,
			func(s *Settings) {
				s.ModelConfig = map[string]ModelConfig{"m": {
					Wire: WireOpenAI, BaseURL: "http://x", APIKey: "k", APIKeyEnv: "E", ModelName: "mn", ContextWindow: 1000,
					MaxTokens: 2, MaxTokensField: MaxTokensFieldMaxCompletionTokens, PromptCache: true,
					Thinking: "on", ThinkingBudget: 3, ReasoningEffort: "high", ChatTemplateEnableThinking: true,
					Headers:         map[string]string{"H": "v"},
					Retry:           &RetryConfig{Mode: RetryModeFixed, MaxRetries: intp(4), BaseMs: 5, MaxDelayMs: 6},
					HeaderTimeoutMs: 7, IdleTimeoutMs: 8,
				}}
				s.DefaultModel = "m"
				s.SystemPrompt = &SystemPromptConfig{Identity: strp("i"), Tools: strp("t"), Style: strp("s"),
					Environment: boolp(false), Append: strp("a")}
				s.ShellTimeoutMs, s.MaxShellTimeoutMs, s.ShellAllowCdOutsideProject = 9, 10, true
				s.ContextWarnPct, s.ContextCritPct, s.RenderThrottleMs = 0.5, 0.6, 11
				s.Retry = &RetryConfig{Mode: RetryModeExponential, MaxRetries: intp(12), BaseMs: 13, MaxDelayMs: 14}
				s.AutoCompactMode, s.AutoCompactPct, s.AutoCompactLeftover = CompactModeLeftover, 0.7, 15
				s.AutoCompactPrompt, s.CacheSudoPassword = "p", true
				s.WebSearch = &WebSearchConfig{Backend: "searxng", BaseURL: "http://s", MaxResults: 16, FetchMaxBytes: 17}
				s.AutoMode = &AutoModeConfig{Model: "m", MaxClassifierRetries: intp(18), MaxTokens: 19, TimeoutMs: 20}
				s.Theme = ThemeConfig{Selection: "sel", InlineCodeHighlights: "ich"}
				s.Skills = &SkillsConfig{Enabled: boolp(false), ReattachOnCompact: boolp(true), Disabled: []string{"d"}}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			got, err := Load(g, p)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			want := Settings{AutoCompact: true, ModelConfig: map[string]ModelConfig{}}
			c.want(&want)
			got.sources = nil
			if !reflect.DeepEqual(got, want) {
				t.Errorf("settings differ:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestLoad_EveryKeyCaseSetsEveryField(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", everyKeyJSON)
	s, err := Load(g, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, v := range []reflect.Value{reflect.ValueOf(s), reflect.ValueOf(s.ModelConfig["m"])} {
		for i := range v.NumField() {
			if v.Field(i).IsZero() {
				t.Errorf("%s.%s is zero: add it to the every key case", v.Type(), v.Type().Field(i).Name)
			}
		}
	}
}

func TestLoad_MissingFiles(t *testing.T) {
	dir := t.TempDir()
	for _, paths := range [][2]string{{"", ""}, {filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")}} {
		s, err := Load(paths[0], paths[1])
		if err != nil {
			t.Fatalf("Load(%q, %q): %v", paths[0], paths[1], err)
		}
		if !s.AutoCompact {
			t.Error("AutoCompact = false, want true when no file sets it")
		}
	}
}

func TestLoad_BadFileErrorNamesPath(t *testing.T) {
	dir := t.TempDir()
	none := filepath.Join(dir, "none.json")
	for _, c := range []struct{ name, body string }{
		{"invalid JSON", `{"defaultModel": `},
		{"wrong type", `{"shellTimeoutMs": "fast"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			bad := writeRaw(t, dir, "settings.json", c.body)
			for _, paths := range [][2]string{{bad, none}, {none, bad}} {
				_, err := Load(paths[0], paths[1])
				if err == nil || !strings.Contains(err.Error(), bad) {
					t.Errorf("Load(%q, %q): err = %v, want an error naming %s", paths[0], paths[1], err, bad)
				}
			}
		})
	}
}

func TestResolveAPIKey(t *testing.T) {
	t.Setenv("TEST_API_KEY_VAR", "env-value")
	t.Setenv("TEST_API_KEY_EMPTY", "")
	cases := []struct {
		name    string
		cfg     ModelConfig
		want    string
		wantEnv string
	}{
		{"literal key", ModelConfig{APIKey: "literal-key"}, "literal-key", ""},
		{"env var", ModelConfig{APIKeyEnv: "TEST_API_KEY_VAR"}, "env-value", ""},
		{"literal takes precedence over env", ModelConfig{APIKey: "literal", APIKeyEnv: "TEST_API_KEY_VAR"}, "literal", ""},
		{"neither returns an empty key", ModelConfig{}, "", ""},
		{"env var empty", ModelConfig{APIKeyEnv: "TEST_API_KEY_EMPTY"}, "", "TEST_API_KEY_EMPTY"},
		{"env var unset", ModelConfig{APIKeyEnv: "TEST_API_KEY_SURELY_UNSET_9F2C"}, "", "TEST_API_KEY_SURELY_UNSET_9F2C"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			key, err := ResolveAPIKey(c.cfg)
			if c.wantEnv != "" {
				if !errors.Is(err, ErrAPIKeyEnvNotSet) || !strings.Contains(err.Error(), c.wantEnv) {
					t.Errorf("err = %v, want ErrAPIKeyEnvNotSet naming %s", err, c.wantEnv)
				}
				return
			}
			if err != nil || key != c.want {
				t.Errorf("got %q, %v; want %q and no error", key, err, c.want)
			}
		})
	}
}

func TestAutoModeAccessors(t *testing.T) {
	cases := []struct {
		name        string
		s           Settings
		wantRetries int
		wantTokens  int
		wantTimeout time.Duration
	}{
		{"no autoMode", Settings{}, DefaultMaxClassifierRetries, DefaultAutoClassifierMaxTokens, DefaultAutoClassifierTimeout},
		{"empty autoMode", Settings{AutoMode: &AutoModeConfig{}}, DefaultMaxClassifierRetries, DefaultAutoClassifierMaxTokens, DefaultAutoClassifierTimeout},
		{"all set", Settings{AutoMode: &AutoModeConfig{MaxClassifierRetries: intp(4), MaxTokens: 4096, TimeoutMs: 120000}},
			4, 4096, 120 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.s.MaxClassifierRetries(); got != c.wantRetries {
				t.Errorf("MaxClassifierRetries = %d, want %d", got, c.wantRetries)
			}
			if got := c.s.ClassifierMaxTokens(); got != c.wantTokens {
				t.Errorf("ClassifierMaxTokens = %d, want %d", got, c.wantTokens)
			}
			if got := c.s.ClassifierTimeout(); got != c.wantTimeout {
				t.Errorf("ClassifierTimeout = %v, want %v", got, c.wantTimeout)
			}
		})
	}
}

func TestDefaultPaths(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, ".gohome", "settings.json")
	if g, p := DefaultGlobalPath(dir), DefaultProjectPath(dir); g != want || p != want {
		t.Errorf("paths = %q, %q, want %q", g, p, want)
	}
}

func TestEffectiveRetry(t *testing.T) {
	zero, three := 0, 3
	def := EffectiveRetry(nil, nil)
	if def.Mode != DefaultRetryMode || *def.MaxRetries != DefaultRetryMaxRetries || def.BaseMs != DefaultRetryBaseMs || def.MaxDelayMs != DefaultRetryMaxDelayMs {
		t.Errorf("defaults = %+v", def)
	}
	global := &RetryConfig{Mode: RetryModeFixed, MaxRetries: &three, BaseMs: 100}
	model := &RetryConfig{MaxRetries: &zero, MaxDelayMs: 900}
	got := EffectiveRetry(global, model)
	if got.Mode != RetryModeFixed || *got.MaxRetries != 0 || got.BaseMs != 100 || got.MaxDelayMs != 900 {
		t.Errorf("merged = %+v (maxRetries %d)", got, *got.MaxRetries)
	}
	*got.MaxRetries = 9
	if zero != 0 {
		t.Error("EffectiveRetry result aliases the model maxRetries")
	}
}

func TestWebSearchConfig_Validate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     WebSearchConfig
		wantErr bool
	}{
		{"http ip", WebSearchConfig{Backend: "searxng", BaseURL: "http://192.168.1.5:8080"}, false},
		{"https path", WebSearchConfig{Backend: "searxng", BaseURL: "https://s.example/sub"}, false},
		{"empty backend", WebSearchConfig{BaseURL: "http://x"}, true},
		{"brave backend", WebSearchConfig{Backend: "brave", BaseURL: "http://x"}, true},
		{"empty baseURL", WebSearchConfig{Backend: "searxng"}, true},
		{"ftp scheme", WebSearchConfig{Backend: "searxng", BaseURL: "ftp://x"}, true},
		{"no scheme", WebSearchConfig{Backend: "searxng", BaseURL: "192.168.1.5:8080"}, true},
		{"no host", WebSearchConfig{Backend: "searxng", BaseURL: "http://"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoad_Errors(t *testing.T) {
	budget := func(rest string) string { return modelWith("anthropic", `, "thinkingBudget": `+rest) }
	cases := []struct {
		name            string
		global, project string
		wantErr         string
	}{
		{"bad retry mode", `{"retry": {"mode": "linear"}}`, ``, `retry: mode "linear" is not valid`},
		{"maxRetries below -1", `{"retry": {"maxRetries": -2}}`, ``, "retry: maxRetries -2 is not valid"},
		{"negative baseMs", `{"retry": {"baseMs": -5}}`, ``, "retry: baseMs -5 is not valid"},
		{"negative maxDelayMs", `{"retry": {"maxDelayMs": -1}}`, ``, "retry: maxDelayMs -1 is not valid"},
		{"maxDelay below base", `{"retry": {"baseMs": 5000, "maxDelayMs": 1000}}`, ``, "retry: maxDelayMs 1000 is less than baseMs 5000"},
		{"model retry block", modelWith("openai", `, "retry": {"mode": "slow"}`), ``, `model config "m" retry: mode "slow" is not valid`},
		{"model base above global cap",
			`{"retry": {"maxDelayMs": 1000}, "modelConfig": {"m": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 1000, "retry": {"baseMs": 2000}}}}`,
			``, `model config "m" retry: maxDelayMs 1000 is less than baseMs 2000`},
		{"classifier retries", `{"autoMode": {"maxClassifierRetries": -1}}`, ``, "autoMode.maxClassifierRetries: must be 0 or more"},
		{"classifier maxTokens", `{"autoMode": {"maxTokens": -1}}`, ``, "autoMode.maxTokens: must be 0 or more"},
		{"classifier timeoutMs", `{"autoMode": {"timeoutMs": -10}}`, ``, "autoMode.timeoutMs: must be 0 or more"},
		{"negative headerTimeoutMs", modelWith("openai", `, "headerTimeoutMs": -1`), ``,
			`model config "m": headerTimeoutMs: must be 0 or more`},
		{"negative idleTimeoutMs", modelWith("openai", `, "idleTimeoutMs": -5`), ``,
			`model config "m": idleTimeoutMs: must be 0 or more`},
		{"chatTemplateEnableThinking on anthropic wire", modelWith("anthropic", `, "chatTemplateEnableThinking": true`), ``,
			`model config "m": chatTemplateEnableThinking applies only to the openai wire`},
		{"contextWindow required", `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m"}}}`, ``,
			`model config "a": contextWindow is required`},
		{"unknown autoMode model", `{"autoMode": {"model": "typo"}}`, ``, `autoMode.model "typo" is not a model config`},
		{"unknown autoCompactMode", `{"autoCompactMode": "percent"}`, ``, `autoCompactMode "percent" is not valid`},
		{"compact pct as a percentage", `{"autoCompactPct": 80}`, ``, "autoCompactPct: must be above 0 and below 1"},
		{"compact pct below 0", `{"autoCompactPct": -0.5}`, ``, "autoCompactPct: must be above 0 and below 1"},
		{"compact leftover", `{"autoCompactLeftover": -1}`, ``, "autoCompactLeftover: must be 1 or more"},
		{"warn pct as a percentage", `{"contextWarnPct": 80}`, ``, "contextWarnPct: must be above 0 and at most 1"},
		{"crit pct as a percentage", `{"contextCritPct": 95}`, ``, "contextCritPct: must be above 0 and at most 1"},
		{"warn above crit", `{"contextWarnPct": 0.9, "contextCritPct": 0.5}`, ``, "contextWarnPct: must be below contextCritPct (0.50)"},
		{"warn above the default crit", `{"contextWarnPct": 0.97}`, ``, "contextWarnPct: must be below contextCritPct (0.95)"},
		{"shell timeout", `{"shellTimeoutMs": -5}`, ``, "shellTimeoutMs: must be 1 or more"},
		{"max shell timeout", `{"maxShellTimeoutMs": -5}`, ``, "maxShellTimeoutMs: must be 1 or more"},
		{"web results", `{"webSearch": {"backend": "searxng", "baseURL": "http://s", "maxResults": -1}}`, ``, "webSearch.maxResults: must be 0 or more"},
		{"web URL", `{"webSearch": {"backend": "searxng", "baseURL": "s:8888"}}`, ``, "webSearch.baseURL: must be an http:// or https:// URL with a host"},
		{"model maxTokens", modelWith("openai", `, "maxTokens": -1`), ``, `model config "m": maxTokens: must be 0 or more`},
		{"model baseURL", `{"modelConfig": {"m": {"wire": "openai", "baseURL": "localhost:80", "modelName": "m", "contextWindow": 1000}}}`, ``,
			`model config "m": baseURL: must be an http:// or https:// URL with a host`},
		{"model budget", budget("5"), ``, `model config "m": thinkingBudget 5 is below the minimum of 1024`},
		{"unknown thinking with a budget", budget(`2048, "thinking": "bogus"`), ``, `model config "m": unknown thinking value "bogus"`},
		{"wrong project value over a right one", `{"autoCompactPct": 0.5}`, `{"autoCompactPct": 80}`, "autoCompactPct: must be above 0 and below 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			_, err := Load(g, p)
			if err == nil || !strings.Contains(err.Error(), ".json: "+c.wantErr) {
				t.Errorf("err = %v, want a file name and then %q", err, c.wantErr)
			}
		})
	}
}

func TestLoad_KeepsValidValues(t *testing.T) {
	for _, body := range []string{
		`{"shellTimeoutMs": 0, "maxShellTimeoutMs": 0, "contextWarnPct": 0, "contextCritPct": 0, "renderThrottleMs": 0,
		  "autoCompactPct": 0, "autoCompactLeftover": 0, "retry": {"mode": "", "maxRetries": 0, "baseMs": 0, "maxDelayMs": 0},
		  "webSearch": {"backend": "", "baseURL": "", "maxResults": 0, "fetchMaxBytes": 0},
		  "autoMode": {"model": "", "maxClassifierRetries": 0, "maxTokens": 0, "timeoutMs": 0}}`,
		modelWith("anthropic", `, "maxTokens": 0, "thinkingBudget": 0, "headerTimeoutMs": 0, "idleTimeoutMs": 0`),
		modelWith("openai", `, "reasoningEffort": "xhigh"`),
		`{"renderThrottleMs": -1}`,
		`{"retry": {"mode": "fixed", "baseMs": 5000, "maxDelayMs": 1000}}`,
		`{"retry": {"mode": "fixed", "maxRetries": -1, "baseMs": 60000}}`,
		`{"defaultModel": "not here"}`,
		`{"contextCritPct": 1}`,
	} {
		if _, err := Load(writeRaw(t, t.TempDir(), "g.json", body), ""); err != nil {
			t.Errorf("Load(%s): %v", body, err)
		}
	}
}

func TestLoad_DocsExamples(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "CONFIGURATION.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(data), "\r\n", "\n")
	for _, c := range []struct {
		heading string
		models  []int
	}{
		{"## Example", []int{2}},
		{"## Slow servers and overnight runs", []int{1, 1}},
	} {
		_, section, _ := strings.Cut(doc, "\n"+c.heading+"\n")
		section, _, _ = strings.Cut(section, "\n## ")
		blocks := strings.Split(section, "```json\n")[1:]
		if len(blocks) != len(c.models) {
			t.Fatalf("%s: %d examples, want %d", c.heading, len(blocks), len(c.models))
		}
		for i, b := range blocks {
			body, _, _ := strings.Cut(b, "```")
			s, _, err := DiagnoseStartup(writeRaw(t, t.TempDir(), "g.json", body), "", "")
			if err != nil || len(s.ModelConfig) != c.models[i] {
				t.Errorf("%s, example %d: %d models, err %v", c.heading, i+1, len(s.ModelConfig), err)
			}
			dec := json.NewDecoder(strings.NewReader(body))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&Settings{}); err != nil {
				t.Errorf("%s, example %d: %v", c.heading, i+1, err)
			}
		}
	}
}

func TestCheckObjects_GlobalValueHiddenByProject(t *testing.T) {
	g, p := `{"defaultModel": "m", "autoCompactPct": 80, `+strings.TrimPrefix(modelWith("openai", ``), "{"), `{"autoCompactPct": 0.5}`
	gp, pp := writeLayers(t, g, p)
	if _, err := Load(gp, pp); err != nil {
		t.Errorf("Load: %v, want the project value", err)
	}
	_, err := CheckObjects(obj(t, g), obj(t, p))
	if err == nil || !strings.Contains(err.Error(), "the global settings: autoCompactPct") {
		t.Errorf("CheckObjects: %v, want the global value refused", err)
	}
}
