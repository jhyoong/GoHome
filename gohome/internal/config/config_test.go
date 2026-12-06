package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Task 2.1: ModelConfig + Settings structs
func TestSettings_ParseModelConfig(t *testing.T) {
	raw := `{"modelConfig":{"e1":{"wire":"anthropic","baseURL":"http://x","apiKeyEnv":"K","modelName":"m","contextWindow":200000}},"defaultModel":"e1"}`

	var s Settings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	e, ok := s.ModelConfig["e1"]
	if !ok {
		t.Fatal("expected model config 'e1' to exist")
	}
	if e.Wire != WireAnthropic {
		t.Errorf("Wire: got %q, want %q", e.Wire, WireAnthropic)
	}
	if e.ContextWindow != 200000 {
		t.Errorf("ContextWindow: got %d, want 200000", e.ContextWindow)
	}
	if s.DefaultModel != "e1" {
		t.Errorf("DefaultModel: got %q, want %q", s.DefaultModel, "e1")
	}
}

// Task 2.2: Load + merge global and project settings
func writeJSON(t *testing.T, dir, name string, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestLoad_MergesGlobalAndProject(t *testing.T) {
	dir := t.TempDir()

	global := Settings{
		ModelConfig: map[string]ModelConfig{
			"shared":      {Wire: WireAnthropic, BaseURL: "http://global", ModelName: "g", ContextWindow: 8000},
			"only-global": {Wire: WireOpenAI, BaseURL: "http://og", ModelName: "og", ContextWindow: 8000},
		},
		DefaultModel: "shared",
	}
	project := Settings{
		ModelConfig: map[string]ModelConfig{
			"shared":       {Wire: WireOpenAI, BaseURL: "http://project", ModelName: "p", ContextWindow: 8000},
			"only-project": {Wire: WireAnthropic, BaseURL: "http://op", ModelName: "op", ContextWindow: 8000},
		},
		DefaultModel: "shared",
	}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Project overrides shared key
	if merged.ModelConfig["shared"].Wire != WireOpenAI {
		t.Errorf("shared.Wire: got %q, want %q", merged.ModelConfig["shared"].Wire, WireOpenAI)
	}
	if merged.ModelConfig["shared"].BaseURL != "http://project" {
		t.Errorf("shared.BaseURL: got %q, want http://project", merged.ModelConfig["shared"].BaseURL)
	}

	// Global-only key preserved
	if _, ok := merged.ModelConfig["only-global"]; !ok {
		t.Error("expected only-global model config to be present")
	}

	// Project-only key present
	if _, ok := merged.ModelConfig["only-project"]; !ok {
		t.Error("expected only-project model config to be present")
	}

	// Project defaultModel wins
	if merged.DefaultModel != "shared" {
		t.Errorf("DefaultModel: got %q, want shared", merged.DefaultModel)
	}
}

func TestLoad_ProjectDefaultModelWins(t *testing.T) {
	dir := t.TempDir()

	global := Settings{DefaultModel: "global-default"}
	project := Settings{DefaultModel: "project-default"}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.DefaultModel != "project-default" {
		t.Errorf("DefaultModel: got %q, want project-default", merged.DefaultModel)
	}
}

func TestLoad_GlobalDefaultKeptWhenProjectEmpty(t *testing.T) {
	dir := t.TempDir()

	global := Settings{DefaultModel: "global-default"}
	project := Settings{} // no defaultModel

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.DefaultModel != "global-default" {
		t.Errorf("DefaultModel: got %q, want global-default", merged.DefaultModel)
	}
}

func TestLoad_MissingFilesNotError(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(filepath.Join(dir, "no-global.json"), filepath.Join(dir, "no-project.json"))
	if err != nil {
		t.Errorf("expected no error for missing files, got: %v", err)
	}
}

// Task 2.3: API key resolution
func TestResolveAPIKey_LiteralKey(t *testing.T) {
	key, err := ResolveAPIKey(ModelConfig{APIKey: "literal-key"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "literal-key" {
		t.Errorf("got %q, want literal-key", key)
	}
}

func TestResolveAPIKey_EnvVar(t *testing.T) {
	t.Setenv("TEST_API_KEY_VAR", "env-value")
	key, err := ResolveAPIKey(ModelConfig{APIKeyEnv: "TEST_API_KEY_VAR"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "env-value" {
		t.Errorf("got %q, want env-value", key)
	}
}

func TestResolveAPIKey_LiteralTakesPrecedenceOverEnv(t *testing.T) {
	t.Setenv("TEST_API_KEY_BOTH", "env-value")
	key, err := ResolveAPIKey(ModelConfig{APIKey: "literal", APIKeyEnv: "TEST_API_KEY_BOTH"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "literal" {
		t.Errorf("got %q, want literal", key)
	}
}

func TestResolveAPIKey_NeitherReturnsEmptyKey(t *testing.T) {
	key, err := ResolveAPIKey(ModelConfig{})
	if err != nil || key != "" {
		t.Errorf("got %q, %v; want empty key and no error", key, err)
	}
}

func TestResolveAPIKey_EnvVarUnsetOrEmptyIsError(t *testing.T) {
	t.Setenv("TEST_API_KEY_EMPTY", "")
	for _, name := range []string{"TEST_API_KEY_EMPTY", "TEST_API_KEY_SURELY_UNSET_9F2C"} {
		_, err := ResolveAPIKey(ModelConfig{APIKeyEnv: name})
		if !errors.Is(err, ErrAPIKeyEnvNotSet) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: got %v, want ErrAPIKeyEnvNotSet naming the variable", name, err)
		}
	}
}

// Task 2.4: Default paths
func TestDefaultGlobalPath(t *testing.T) {
	p, err := DefaultGlobalPath()
	if err != nil {
		t.Fatalf("DefaultGlobalPath: %v", err)
	}
	suffix := filepath.Join(".gohome", "settings.json")
	if !strings.HasSuffix(p, suffix) {
		t.Errorf("path %q does not end with %q", p, suffix)
	}
}

func TestDefaultProjectPath(t *testing.T) {
	cwd := t.TempDir()
	p := DefaultProjectPath(cwd)
	suffix := filepath.Join(".gohome", "settings.json")
	if !strings.HasSuffix(p, suffix) {
		t.Errorf("path %q does not end with %q", p, suffix)
	}
	if !strings.HasPrefix(p, cwd) {
		t.Errorf("path %q does not start with cwd %q", p, cwd)
	}
}

// Task: new Settings fields — merge behaviour
func TestLoad_MergesNewSettingsFields(t *testing.T) {
	dir := t.TempDir()

	global := Settings{ShellTimeoutMs: 60000, ContextWarnPct: 0.70}
	project := Settings{ShellTimeoutMs: 90000}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.ShellTimeoutMs != 90000 {
		t.Errorf("ShellTimeoutMs: got %d, want 90000", merged.ShellTimeoutMs)
	}
	if merged.ContextWarnPct != 0.70 {
		t.Errorf("ContextWarnPct: got %v, want 0.70", merged.ContextWarnPct)
	}
}

func TestLoad_ProjectRetryMergesFieldByField(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"retry": {"mode": "fixed", "maxRetries": 5, "baseMs": 1000}}`)
	p := writeRaw(t, dir, "p.json", `{"retry": {"maxRetries": -1}}`)

	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	r := EffectiveRetry(s.Retry, nil)
	if r.Mode != RetryModeFixed || *r.MaxRetries != -1 || r.BaseMs != 1000 || r.MaxDelayMs != DefaultRetryMaxDelayMs {
		t.Errorf("retry = %+v (maxRetries %d)", r, *r.MaxRetries)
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
	// The result must not alias the inputs.
	*got.MaxRetries = 9
	if zero != 0 {
		t.Error("EffectiveRetry result aliases the model maxRetries")
	}
}

func TestLoad_RetryValidation(t *testing.T) {
	model := `"modelConfig": {"m": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 1000%s}}`
	cases := []struct {
		name, json, wantErr string
	}{
		{"bad mode", `{"retry": {"mode": "linear"}}`, `retry: mode "linear" is not valid`},
		{"maxRetries below -1", `{"retry": {"maxRetries": -2}}`, "retry: maxRetries -2 is not valid"},
		{"negative baseMs", `{"retry": {"baseMs": -5}}`, "retry: baseMs -5 is not valid"},
		{"negative maxDelayMs", `{"retry": {"maxDelayMs": -1}}`, "retry: maxDelayMs -1 is not valid"},
		{"maxDelay below base", `{"retry": {"baseMs": 5000, "maxDelayMs": 1000}}`, "maxDelayMs 1000 is less than baseMs 5000"},
		{"model block", `{` + fmt.Sprintf(model, `, "retry": {"mode": "slow"}`) + `}`, `model config "m" retry: mode "slow" is not valid`},
		{"model base above global cap", `{"retry": {"maxDelayMs": 1000}, ` + fmt.Sprintf(model, `, "retry": {"baseMs": 2000}`) + `}`, `model config "m" retry: maxDelayMs 1000 is less than baseMs 2000`},
		{"classifier retries", `{"autoMode": {"maxClassifierRetries": -1}}`, "autoMode.maxClassifierRetries -1 is not valid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := writeRaw(t, t.TempDir(), "g.json", c.json)
			_, err := Load(g, "")
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}

	ok := []string{
		`{"retry": {"mode": "fixed", "baseMs": 60000}}`,
		`{"retry": {"mode": "exponential", "maxRetries": -1, "baseMs": 1, "maxDelayMs": 1}}`,
		`{"retry": {"maxRetries": 0}, "autoMode": {"maxClassifierRetries": 0}}`,
	}
	for _, js := range ok {
		g := writeRaw(t, t.TempDir(), "g.json", js)
		if _, err := Load(g, ""); err != nil {
			t.Errorf("Load(%s): %v", js, err)
		}
	}
}

func TestMaxClassifierRetries(t *testing.T) {
	if got := (Settings{}).MaxClassifierRetries(); got != DefaultMaxClassifierRetries {
		t.Errorf("default = %d", got)
	}
	n := 4
	if got := (Settings{AutoMode: &AutoModeConfig{MaxClassifierRetries: &n}}).MaxClassifierRetries(); got != 4 {
		t.Errorf("set = %d, want 4", got)
	}
}

func TestLoad_ZeroValuesPreserveGlobal(t *testing.T) {
	dir := t.TempDir()

	global := Settings{ContextCritPct: 0.90}
	project := Settings{} // ContextCritPct zero — should not override

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.ContextCritPct != 0.90 {
		t.Errorf("ContextCritPct: got %v, want 0.90", merged.ContextCritPct)
	}
}

func TestLoad_ModelConfigMaxTokensAndThinkingBudget(t *testing.T) {
	dir := t.TempDir()

	global := Settings{
		ModelConfig: map[string]ModelConfig{
			"main": {
				Wire:           WireAnthropic,
				BaseURL:        "http://x",
				ModelName:      "m",
				MaxTokens:      8192,
				ThinkingBudget: 4096,
				ContextWindow:  32000,
			},
		},
		DefaultModel: "main",
	}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", Settings{})

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ep, ok := merged.ModelConfig["main"]
	if !ok {
		t.Fatal("expected model config 'main' to be present")
	}
	if ep.MaxTokens != 8192 {
		t.Errorf("MaxTokens: got %d, want 8192", ep.MaxTokens)
	}
	if ep.ThinkingBudget != 4096 {
		t.Errorf("ThinkingBudget: got %d, want 4096", ep.ThinkingBudget)
	}
}

func TestLoad_RenderThrottleMsMerge(t *testing.T) {
	dir := t.TempDir()

	global := Settings{RenderThrottleMs: 50}
	project := Settings{RenderThrottleMs: 100}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.RenderThrottleMs != 100 {
		t.Errorf("RenderThrottleMs: got %d, want 100", merged.RenderThrottleMs)
	}
}

func TestLoad_RenderThrottleMsZeroPreservesGlobal(t *testing.T) {
	dir := t.TempDir()

	global := Settings{RenderThrottleMs: 50}
	project := Settings{}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.RenderThrottleMs != 50 {
		t.Errorf("RenderThrottleMs: got %d, want 50 (should preserve global)", merged.RenderThrottleMs)
	}
}

func TestLoad_MergesAutoCompactFields(t *testing.T) {
	dir := t.TempDir()

	global := Settings{
		AutoCompact:     true,
		AutoCompactMode: "percentage",
		AutoCompactPct:  0.85,
	}
	project := Settings{
		AutoCompactMode:     "leftover",
		AutoCompactLeftover: 64000,
		AutoCompactPrompt:   "custom prompt",
	}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !merged.AutoCompact {
		t.Error("AutoCompact: got false, want true")
	}
	if merged.AutoCompactMode != "leftover" {
		t.Errorf("AutoCompactMode: got %q, want leftover", merged.AutoCompactMode)
	}
	if merged.AutoCompactPct != 0.85 {
		t.Errorf("AutoCompactPct: got %v, want 0.85", merged.AutoCompactPct)
	}
	if merged.AutoCompactLeftover != 64000 {
		t.Errorf("AutoCompactLeftover: got %d, want 64000", merged.AutoCompactLeftover)
	}
	if merged.AutoCompactPrompt != "custom prompt" {
		t.Errorf("AutoCompactPrompt: got %q, want 'custom prompt'", merged.AutoCompactPrompt)
	}
}

func TestLoad_AutoCompactZeroPreservesGlobal(t *testing.T) {
	dir := t.TempDir()

	global := Settings{
		AutoCompactPct:      0.90,
		AutoCompactLeftover: 16000,
	}
	project := Settings{}

	gPath := writeJSON(t, dir, "global.json", global)
	pPath := writeJSON(t, dir, "project.json", project)

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.AutoCompactPct != 0.90 {
		t.Errorf("AutoCompactPct: got %v, want 0.90", merged.AutoCompactPct)
	}
	if merged.AutoCompactLeftover != 16000 {
		t.Errorf("AutoCompactLeftover: got %d, want 16000", merged.AutoCompactLeftover)
	}
}

func TestEffectiveRenderThrottleMs(t *testing.T) {
	cases := []struct {
		in, want int
	}{
		{0, DefaultRenderThrottleMs},
		{-1, 0},
		{-100, 0},
		{50, 50},
	}
	for _, c := range cases {
		if got := EffectiveRenderThrottleMs(c.in); got != c.want {
			t.Errorf("EffectiveRenderThrottleMs(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestLoad_CacheSudoPasswordDefaultsFalse(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", Settings{})
	pPath := writeJSON(t, dir, "project.json", Settings{})
	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.CacheSudoPassword {
		t.Error("CacheSudoPassword: got true, want false")
	}
}

func TestLoad_CacheSudoPasswordMerge(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name            string
		global, project bool
		want            bool
	}{
		{"global on", true, false, true},
		{"project on", false, true, true},
		{"both off", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gPath := writeJSON(t, dir, "g-"+tc.name+".json", Settings{CacheSudoPassword: tc.global})
			pPath := writeJSON(t, dir, "p-"+tc.name+".json", Settings{CacheSudoPassword: tc.project})
			merged, err := Load(gPath, pPath)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if merged.CacheSudoPassword != tc.want {
				t.Errorf("got %v, want %v", merged.CacheSudoPassword, tc.want)
			}
		})
	}
}

func TestLoad_InvalidJSONIsError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(bad, []byte(`{"defaultModel": `), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{bad, filepath.Join(dir, "none.json")}, {filepath.Join(dir, "none.json"), bad}} {
		_, err := Load(c[0], c[1])
		if err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if !strings.Contains(err.Error(), bad) {
			t.Errorf("error %q should mention path %q", err, bad)
		}
	}
	if _, err := LoadAnnotated(bad, ""); err == nil {
		t.Error("LoadAnnotated: expected error")
	}
}

func TestLoad_MissingFilesNoError(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoad_ProjectFalseOverridesGlobalTrue(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "g.json")
	p := filepath.Join(dir, "p.json")
	_ = os.WriteFile(g, []byte(`{"autoCompact":true,"cacheSudoPassword":true}`), 0o600)
	_ = os.WriteFile(p, []byte(`{"autoCompact":false,"cacheSudoPassword":false}`), 0o600)
	s, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if s.AutoCompact || s.CacheSudoPassword {
		t.Errorf("got autoCompact=%v cacheSudoPassword=%v, want false/false", s.AutoCompact, s.CacheSudoPassword)
	}
	a, err := LoadAnnotated(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if a.Sources["autoCompact"] != SourceProject || a.Sources["cacheSudoPassword"] != SourceProject {
		t.Errorf("sources: %v", a.Sources)
	}
	// Unset in project keeps global.
	_ = os.WriteFile(p, []byte(`{}`), 0o600)
	s, _ = Load(g, p)
	if !s.AutoCompact || !s.CacheSudoPassword {
		t.Error("global true should survive empty project")
	}
}

func TestLoad_LegacyTargetPctKeyIgnored(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "g.json")
	_ = os.WriteFile(g, []byte(`{"defaultModel":"x","autoCompactTargetPct":0.5}`), 0o600)
	s, err := Load(g, "")
	if err != nil || s.DefaultModel != "x" {
		t.Fatalf("got %v, %v", s, err)
	}
}

func TestLoad_WebSearchMergedFieldByField(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"webSearch": map[string]any{
		"backend": "searxng", "baseURL": "http://10.0.0.1:8080", "maxResults": 3}})
	pPath := writeJSON(t, dir, "project.json", map[string]any{"webSearch": map[string]any{
		"backend": "searxng", "baseURL": "http://10.0.0.2:8080"}})

	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.WebSearch == nil {
		t.Fatal("WebSearch is nil")
	}
	if merged.WebSearch.BaseURL != "http://10.0.0.2:8080" {
		t.Errorf("BaseURL: got %q", merged.WebSearch.BaseURL)
	}
	if merged.WebSearch.MaxResults != 3 {
		t.Errorf("MaxResults: got %d, want 3 (kept from global)", merged.WebSearch.MaxResults)
	}
}

func TestLoad_WebSearchAbsentIsNil(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"defaultModel": "a"})
	pPath := writeJSON(t, dir, "project.json", map[string]any{})
	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.WebSearch != nil {
		t.Errorf("WebSearch: got %+v, want nil", merged.WebSearch)
	}
}

func TestWebSearchConfig_Effective(t *testing.T) {
	e := WebSearchConfig{}.Effective()
	if e.MaxResults != 5 || e.FetchMaxBytes != 50000 {
		t.Errorf("defaults: got %+v", e)
	}
	e = WebSearchConfig{MaxResults: 7, FetchMaxBytes: 100}.Effective()
	if e.MaxResults != 7 || e.FetchMaxBytes != 100 {
		t.Errorf("set values: got %+v", e)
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

func TestLoadAnnotated_WebSearchSource(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{})
	pPath := writeJSON(t, dir, "project.json", map[string]any{"webSearch": map[string]any{
		"backend": "searxng", "baseURL": "http://10.0.0.2:8080"}})
	a, err := LoadAnnotated(gPath, pPath)
	if err != nil {
		t.Fatalf("LoadAnnotated: %v", err)
	}
	if a.Sources["webSearch"] != SourceProject {
		t.Errorf("source: got %v, want project", a.Sources["webSearch"])
	}
}

func TestAutoModeGlobalOnly(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"autoMode": map[string]any{"model": "fast"}})
	a, err := LoadAnnotated(gPath, filepath.Join(dir, "missing.json"))
	if err != nil {
		t.Fatalf("LoadAnnotated: %v", err)
	}
	if a.AutoMode == nil || a.AutoMode.Model != "fast" {
		t.Fatalf("AutoMode: got %+v", a.AutoMode)
	}
	if a.Sources["autoMode"] != SourceGlobal {
		t.Errorf("source: got %v", a.Sources["autoMode"])
	}
}

func TestAutoModeProjectReplacesGlobal(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"autoMode": map[string]any{"model": "fast"}})
	pPath := writeJSON(t, dir, "project.json", map[string]any{"autoMode": map[string]any{"model": "local"}})
	a, err := LoadAnnotated(gPath, pPath)
	if err != nil {
		t.Fatalf("LoadAnnotated: %v", err)
	}
	if a.AutoMode == nil || a.AutoMode.Model != "local" {
		t.Fatalf("AutoMode: got %+v", a.AutoMode)
	}
	if a.Sources["autoMode"] != SourceProject {
		t.Errorf("source: got %v", a.Sources["autoMode"])
	}
}

func TestAutoModeAbsent(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"defaultModel": "a"})
	s, err := Load(gPath, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.AutoMode != nil {
		t.Errorf("AutoMode: got %+v, want nil", s.AutoMode)
	}
}

func TestLoad_ThemeProjectOverridesPerKey(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"theme": map[string]any{
		"selection": "plum", "inlineCodeHighlights": "teal"}})
	pPath := writeJSON(t, dir, "project.json", map[string]any{"theme": map[string]any{
		"selection": "#112233"}})
	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.Theme.Selection != "#112233" {
		t.Errorf("Selection: got %q", merged.Theme.Selection)
	}
	if merged.Theme.InlineCodeHighlights != "teal" {
		t.Errorf("InlineCodeHighlights: got %q", merged.Theme.InlineCodeHighlights)
	}
}

func TestLoad_ThemeAbsentIsEmpty(t *testing.T) {
	dir := t.TempDir()
	gPath := writeJSON(t, dir, "global.json", map[string]any{"defaultModel": "a"})
	pPath := writeJSON(t, dir, "project.json", map[string]any{})
	merged, err := Load(gPath, pPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if merged.Theme != (ThemeConfig{}) {
		t.Errorf("Theme: got %+v, want empty", merged.Theme)
	}
}

// writeRaw writes body to dir/name and returns the path.
func writeRaw(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestLoad_ModelConfigMergedFieldByField(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"modelConfig": {
		"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m", "apiKeyEnv": "K", "contextWindow": 32000,
		      "headers": {"X-One": "1", "X-Two": "2"}},
		"b": {"wire": "anthropic", "baseURL": "http://b", "modelName": "mb", "contextWindow": 8000}}}`)
	p := writeRaw(t, dir, "p.json", `{"modelConfig": {
		"a": {"baseURL": "http://p", "headers": {"X-Two": "two"}},
		"c": {"wire": "openai", "baseURL": "http://c", "modelName": "mc", "contextWindow": 8000}}}`)

	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	a := s.ModelConfig["a"]
	if a.BaseURL != "http://p" || a.Wire != WireOpenAI || a.ModelName != "m" || a.APIKeyEnv != "K" || a.ContextWindow != 32000 {
		t.Errorf("entry a not merged field by field: %+v", a)
	}
	if a.Headers["X-One"] != "1" || a.Headers["X-Two"] != "two" {
		t.Errorf("entry a headers: %v", a.Headers)
	}
	if s.ModelConfig["b"].BaseURL != "http://b" || s.ModelConfig["c"].BaseURL != "http://c" {
		t.Errorf("entries b and c: %+v", s.ModelConfig)
	}
}

func TestLoad_ProjectZeroAndEmptyOverride(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"defaultModel": "a", "autoCompactPrompt": "custom", "shellTimeoutMs": 5000,
		"autoCompactPct": 0.9, "cacheSudoPassword": true}`)
	p := writeRaw(t, dir, "p.json", `{"autoCompactPrompt": "", "shellTimeoutMs": 0, "autoCompactPct": 0,
		"cacheSudoPassword": false}`)

	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.DefaultModel != "a" {
		t.Errorf("DefaultModel = %q, want a (not set in project)", s.DefaultModel)
	}
	if s.AutoCompactPrompt != "" || s.ShellTimeoutMs != 0 || s.AutoCompactPct != 0 || s.CacheSudoPassword {
		t.Errorf("project zero values did not override: %+v", s)
	}
}

func TestLoad_ProjectNullIsNotSet(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"defaultModel": "a", "webSearch": {"backend": "searxng", "baseURL": "http://s"}}`)
	p := writeRaw(t, dir, "p.json", `{"defaultModel": null, "webSearch": null, "modelConfig": null}`)

	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.DefaultModel != "a" || s.WebSearch == nil || s.WebSearch.BaseURL != "http://s" {
		t.Errorf("null project values changed settings: %+v", s)
	}
}

func TestLoad_WrongTypeIsError(t *testing.T) {
	dir := t.TempDir()
	p := writeRaw(t, dir, "p.json", `{"shellTimeoutMs": "fast"}`)
	_, err := Load("", p)
	if err == nil || !strings.Contains(err.Error(), p) {
		t.Errorf("err = %v, want an error naming %s", err, p)
	}
}

func TestLoadAnnotated_PartialProjectBlock(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"shellTimeoutMs": 5000, "modelConfig": {"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m", "contextWindow": 8000}, "b": {"wire": "openai", "baseURL": "http://b", "modelName": "m", "contextWindow": 8000}}}`)
	p := writeRaw(t, dir, "p.json", `{"shellTimeoutMs": 0, "modelConfig": {"a": {"baseURL": "http://p"}}}`)

	a, err := LoadAnnotated(g, p)
	if err != nil {
		t.Fatalf("LoadAnnotated: %v", err)
	}
	if a.Sources["shellTimeoutMs"] != SourceProject {
		t.Errorf("shellTimeoutMs source = %v, want project", a.Sources["shellTimeoutMs"])
	}
	if a.Sources["systemPrompt"] != SourceDefault {
		t.Errorf("systemPrompt source = %v, want default", a.Sources["systemPrompt"])
	}
	if a.ModelSources["a"] != SourceProject || a.ModelSources["b"] != SourceGlobal {
		t.Errorf("model sources = %v, want a=project b=global", a.ModelSources)
	}
}

func TestLoad_ContextWindowRequired(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m"}}}`)
	_, err := Load(g, "")
	if err == nil || !strings.Contains(err.Error(), `"a": contextWindow is required`) {
		t.Errorf("err = %v, want contextWindow required for a", err)
	}
	// A project entry can supply the missing field.
	p := writeRaw(t, dir, "p.json", `{"modelConfig": {"a": {"contextWindow": 16000}}}`)
	if _, err := Load(g, p); err != nil {
		t.Errorf("Load with project contextWindow: %v", err)
	}
}

func TestLoad_AutoCompactOnByDefault(t *testing.T) {
	s, err := Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if !s.AutoCompact {
		t.Error("AutoCompact = false, want true when no file sets it")
	}
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"autoCompact": false}`)
	if s, _ = Load(g, ""); s.AutoCompact {
		t.Error("AutoCompact = true, want false when the file turns it off")
	}
}

func TestLoad_AutoCompactModeChecked(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"autoCompactMode": "percent"}`)
	if _, err := Load(g, ""); err == nil || !strings.Contains(err.Error(), "autoCompactMode") {
		t.Errorf("err = %v, want an autoCompactMode error", err)
	}
	for _, mode := range []string{"", "percentage", "leftover"} {
		g := writeRaw(t, dir, "ok.json", `{"autoCompactMode": "`+mode+`"}`)
		if _, err := Load(g, ""); err != nil {
			t.Errorf("mode %q: %v", mode, err)
		}
	}
}

func TestSettings_Compaction(t *testing.T) {
	got := Settings{AutoCompact: true}.Compaction()
	want := Compaction{Enabled: true, Mode: CompactModePercentage, TriggerPct: DefaultAutoCompactPct, Leftover: DefaultAutoCompactLeftover}
	if got != want {
		t.Errorf("defaults: got %+v, want %+v", got, want)
	}
	got = Settings{AutoCompactMode: "leftover", AutoCompactPct: 0.5, AutoCompactLeftover: 1000, AutoCompactPrompt: "p"}.Compaction()
	want = Compaction{Mode: CompactModeLeftover, TriggerPct: 0.5, Leftover: 1000, Prompt: "p"}
	if got != want {
		t.Errorf("set values: got %+v, want %+v", got, want)
	}
}

func TestLoad_TimeoutValidation(t *testing.T) {
	model := `{"modelConfig": {"m": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 1000%s}}}`
	bad := []struct{ extra, wantErr string }{
		{`, "headerTimeoutMs": -1`, `model config "m": headerTimeoutMs -1 is not valid (use 0 for the default, or more)`},
		{`, "idleTimeoutMs": -5`, `model config "m": idleTimeoutMs -5 is not valid (use 0 for the default, or more)`},
	}
	for _, c := range bad {
		g := writeRaw(t, t.TempDir(), "g.json", fmt.Sprintf(model, c.extra))
		if _, err := Load(g, ""); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: err = %v, want it to contain %q", c.extra, err, c.wantErr)
		}
	}
	g := writeRaw(t, t.TempDir(), "g.json", fmt.Sprintf(model, `, "headerTimeoutMs": 0, "idleTimeoutMs": 900000`))
	s, err := Load(g, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if mc := s.ModelConfig["m"]; mc.HeaderTimeoutMs != 0 || mc.IdleTimeoutMs != 900000 {
		t.Errorf("timeouts = %d, %d, want 0, 900000", mc.HeaderTimeoutMs, mc.IdleTimeoutMs)
	}
}

func TestLoad_ClassifierLimitValidation(t *testing.T) {
	bad := []struct{ json, wantErr string }{
		{`{"autoMode": {"maxTokens": -1}}`, "autoMode.maxTokens -1 is not valid (use 0 for the default, or more)"},
		{`{"autoMode": {"timeoutMs": -10}}`, "autoMode.timeoutMs -10 is not valid (use 0 for the default, or more)"},
	}
	for _, c := range bad {
		g := writeRaw(t, t.TempDir(), "g.json", c.json)
		if _, err := Load(g, ""); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: err = %v, want it to contain %q", c.json, err, c.wantErr)
		}
	}
	g := writeRaw(t, t.TempDir(), "g.json", `{"autoMode": {"maxTokens": 4096, "timeoutMs": 120000}}`)
	s, err := Load(g, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.ClassifierMaxTokens() != 4096 || s.ClassifierTimeout() != 120*time.Second {
		t.Errorf("got %d, %v; want 4096, 2m0s", s.ClassifierMaxTokens(), s.ClassifierTimeout())
	}
}

func TestClassifierLimitDefaults(t *testing.T) {
	for _, s := range []Settings{{}, {AutoMode: &AutoModeConfig{}}} {
		if got := s.ClassifierMaxTokens(); got != DefaultAutoClassifierMaxTokens {
			t.Errorf("maxTokens default = %d, want %d", got, DefaultAutoClassifierMaxTokens)
		}
		if got := s.ClassifierTimeout(); got != DefaultAutoClassifierTimeout {
			t.Errorf("timeout default = %v, want %v", got, DefaultAutoClassifierTimeout)
		}
	}
}

func TestLoad_ChatTemplateEnableThinkingWire(t *testing.T) {
	model := `{"modelConfig": {"m": {"wire": %q, "baseURL": "http://x", "modelName": "m", "contextWindow": 1000, "chatTemplateEnableThinking": true}}}`
	g := writeRaw(t, t.TempDir(), "g.json", fmt.Sprintf(model, "anthropic"))
	want := `model config "m": chatTemplateEnableThinking applies only to the openai wire`
	if _, err := Load(g, ""); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("anthropic wire: err = %v, want it to contain %q", err, want)
	}
	g = writeRaw(t, t.TempDir(), "g.json", fmt.Sprintf(model, "openai"))
	s, err := Load(g, "")
	if err != nil {
		t.Fatalf("openai wire: %v", err)
	}
	if !s.ModelConfig["m"].ChatTemplateEnableThinking {
		t.Error("chatTemplateEnableThinking not loaded")
	}
}

func TestLoad_ShellAllowCdOutsideProject(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "g.json")
	p := filepath.Join(dir, "p.json")
	_ = os.WriteFile(g, []byte(`{"shellAllowCdOutsideProject":true}`), 0o600)
	_ = os.WriteFile(p, []byte(`{}`), 0o600)
	s, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if !s.ShellAllowCdOutsideProject {
		t.Error("global true not loaded")
	}
	_ = os.WriteFile(p, []byte(`{"shellAllowCdOutsideProject":false}`), 0o600)
	a, err := LoadAnnotated(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if a.ShellAllowCdOutsideProject || a.Sources["shellAllowCdOutsideProject"] != SourceProject {
		t.Errorf("project false: got %v from %q", a.ShellAllowCdOutsideProject, a.Sources["shellAllowCdOutsideProject"])
	}
}
