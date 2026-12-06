package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// ErrAPIKeyEnvNotSet is returned when apiKeyEnv names an environment
// variable that is unset or empty.
var ErrAPIKeyEnvNotSet = errors.New("API key environment variable is not set")

// Wire identifies which LLM HTTP protocol a model config speaks.
type Wire string

const (
	WireAnthropic Wire = "anthropic"
	WireOpenAI    Wire = "openai"
)

// ModelConfig holds connection details for a single LLM model config.
type ModelConfig struct {
	Wire          Wire   `json:"wire"`
	BaseURL       string `json:"baseURL"`
	APIKey        string `json:"apiKey,omitempty"`
	APIKeyEnv     string `json:"apiKeyEnv,omitempty"`
	ModelName     string `json:"modelName"`
	ContextWindow int    `json:"contextWindow,omitempty"` // required

	MaxTokens       int    `json:"maxTokens,omitempty"`
	MaxTokensField  string `json:"maxTokensField,omitempty"`
	PromptCache     bool   `json:"promptCache,omitempty"`
	Thinking        string `json:"thinking,omitempty"`
	ThinkingBudget  int    `json:"thinkingBudget,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`

	// ChatTemplateEnableThinking makes thinking "off" send
	// chat_template_kwargs {"enable_thinking": false} on the openai wire.
	// Local servers such as llama.cpp and vLLM pass it to the chat template
	// of models like Qwen3. Off by default: other endpoints may reject the
	// unknown field. Only valid on the openai wire.
	ChatTemplateEnableThinking bool `json:"chatTemplateEnableThinking,omitempty"`

	Headers map[string]string `json:"headers,omitempty"`

	// Retry overrides the global retry settings for this model. Only the
	// fields it sets are overridden.
	Retry *RetryConfig `json:"retry,omitempty"`

	// HeaderTimeoutMs is the longest wait for response headers after a
	// request is sent. IdleTimeoutMs is the longest gap between bytes of a
	// streamed response. 0 means the default (5 minutes); negative values
	// are a config error.
	HeaderTimeoutMs int `json:"headerTimeoutMs,omitempty"`
	IdleTimeoutMs   int `json:"idleTimeoutMs,omitempty"`
}

// Names for the maxTokensField setting: the request field that carries the
// output limit on the OpenAI wire.
const (
	MaxTokensFieldMaxTokens           = "max_tokens"
	MaxTokensFieldMaxCompletionTokens = "max_completion_tokens"
)

// ValidateMaxTokensField checks the maxTokensField setting of model config cfg
// (named name). Empty means the default, max_tokens.
func ValidateMaxTokensField(name string, cfg ModelConfig) error {
	switch cfg.MaxTokensField {
	case "", MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens:
		return nil
	}
	return fmt.Errorf("model config %q: unknown maxTokensField %q (use %q or %q)",
		name, cfg.MaxTokensField, MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens)
}

// Settings is the top-level configuration structure.
type Settings struct {
	ModelConfig       map[string]ModelConfig `json:"modelConfig"`
	DefaultModel      string                 `json:"defaultModel,omitempty"`
	SystemPrompt      *SystemPromptConfig    `json:"systemPrompt,omitempty"`
	ShellTimeoutMs    int                    `json:"shellTimeoutMs,omitempty"`
	MaxShellTimeoutMs int                    `json:"maxShellTimeoutMs,omitempty"`

	// ShellAllowCdOutsideProject lets the shell folder carry over between
	// calls when it is outside the project folder. Off by default: a call
	// that ends outside the project resets the next call to the project.
	ShellAllowCdOutsideProject bool    `json:"shellAllowCdOutsideProject,omitempty"`
	ContextWarnPct             float64 `json:"contextWarnPct,omitempty"`
	ContextCritPct             float64 `json:"contextCritPct,omitempty"`
	RenderThrottleMs           int     `json:"renderThrottleMs,omitempty"`

	// Retry sets how failed LLM requests are retried. A model config's own
	// retry block overrides the fields it sets.
	Retry *RetryConfig `json:"retry,omitempty"`

	AutoCompact         bool    `json:"autoCompact,omitempty"`
	AutoCompactMode     string  `json:"autoCompactMode,omitempty"`
	AutoCompactPct      float64 `json:"autoCompactPct,omitempty"`
	AutoCompactLeftover int     `json:"autoCompactLeftover,omitempty"`
	AutoCompactPrompt   string  `json:"autoCompactPrompt,omitempty"`

	// CacheSudoPassword keeps the sudo password in memory for the rest of the
	// process after the first successful entry. Off by default.
	CacheSudoPassword bool `json:"cacheSudoPassword,omitempty"`

	// WebSearch configures the web_search and web_fetch tools. Nil means
	// the tools are not registered. A project block overrides only the
	// fields it sets.
	WebSearch *WebSearchConfig `json:"webSearch,omitempty"`

	// AutoMode configures the auto approval mode classifier. Nil or an empty
	// model means the classifier uses the active main model. A project block
	// overrides only the fields it sets.
	AutoMode *AutoModeConfig `json:"autoMode,omitempty"`

	// Theme sets TUI colours. Each key in a project block overrides the same
	// key in the global block.
	Theme ThemeConfig `json:"theme,omitzero"`
}

// ThemeConfig is the theme settings block. Values are a preset name or a hex
// code; empty means the default. The TUI validates them.
type ThemeConfig struct {
	Selection            string `json:"selection,omitempty"`
	InlineCodeHighlights string `json:"inlineCodeHighlights,omitempty"`
}

// AutoModeConfig is the autoMode settings block.
type AutoModeConfig struct {
	// Model names a modelConfig entry for the classifier.
	Model string `json:"model,omitempty"`
	// MaxClassifierRetries is the number of retries for a classifier
	// request. Nil means DefaultMaxClassifierRetries. It must be 0 or more.
	MaxClassifierRetries *int `json:"maxClassifierRetries,omitempty"`
	// MaxTokens is the output token limit of a classifier request. 0 means
	// DefaultAutoClassifierMaxTokens; negative is a config error.
	MaxTokens int `json:"maxTokens,omitempty"`
	// TimeoutMs is the time limit of one classifier call in milliseconds,
	// retries included. 0 means DefaultAutoClassifierTimeout; negative is a
	// config error.
	TimeoutMs int `json:"timeoutMs,omitempty"`
}

// ClassifierMaxTokens returns the autoMode.maxTokens setting, or its default.
func (s Settings) ClassifierMaxTokens() int {
	if s.AutoMode == nil || s.AutoMode.MaxTokens <= 0 {
		return DefaultAutoClassifierMaxTokens
	}
	return s.AutoMode.MaxTokens
}

// ClassifierTimeout returns the autoMode.timeoutMs setting, or its default.
func (s Settings) ClassifierTimeout() time.Duration {
	if s.AutoMode == nil || s.AutoMode.TimeoutMs <= 0 {
		return DefaultAutoClassifierTimeout
	}
	return time.Duration(s.AutoMode.TimeoutMs) * time.Millisecond
}

// MaxClassifierRetries returns the autoMode.maxClassifierRetries setting, or
// its default.
func (s Settings) MaxClassifierRetries() int {
	if s.AutoMode == nil || s.AutoMode.MaxClassifierRetries == nil {
		return DefaultMaxClassifierRetries
	}
	return *s.AutoMode.MaxClassifierRetries
}

// Retry modes.
const (
	RetryModeFixed       = "fixed"
	RetryModeExponential = "exponential"
)

// RetryConfig is the retry settings block, used globally and per model.
// An empty mode or a zero baseMs or maxDelayMs means the default (or the
// global value, in a model block). A nil maxRetries means the same.
type RetryConfig struct {
	// Mode is "fixed" (wait baseMs every time) or "exponential" (double the
	// wait each retry, up to maxDelayMs).
	Mode string `json:"mode,omitempty"`
	// MaxRetries is the number of retries: -1 means no limit, 0 means none.
	MaxRetries *int `json:"maxRetries,omitempty"`
	// BaseMs is the first wait in milliseconds.
	BaseMs int `json:"baseMs,omitempty"`
	// MaxDelayMs caps the wait in exponential mode.
	MaxDelayMs int `json:"maxDelayMs,omitempty"`
}

// EffectiveRetry returns the retry settings for a model: the fields set in
// model override those set in global, and the rest get their defaults.
// MaxRetries in the result is never nil.
func EffectiveRetry(global, model *RetryConfig) RetryConfig {
	out := RetryConfig{}
	for _, c := range []*RetryConfig{global, model} {
		if c == nil {
			continue
		}
		if c.Mode != "" {
			out.Mode = c.Mode
		}
		if c.MaxRetries != nil {
			n := *c.MaxRetries
			out.MaxRetries = &n
		}
		if c.BaseMs != 0 {
			out.BaseMs = c.BaseMs
		}
		if c.MaxDelayMs != 0 {
			out.MaxDelayMs = c.MaxDelayMs
		}
	}
	if out.Mode == "" {
		out.Mode = DefaultRetryMode
	}
	if out.MaxRetries == nil {
		n := DefaultRetryMaxRetries
		out.MaxRetries = &n
	}
	if out.BaseMs == 0 {
		out.BaseMs = DefaultRetryBaseMs
	}
	if out.MaxDelayMs == 0 {
		out.MaxDelayMs = DefaultRetryMaxDelayMs
	}
	return out
}

// Validate checks effective retry settings (see EffectiveRetry). where names
// the block in the error, for example "retry" or "model config \"x\" retry".
func (r RetryConfig) Validate(where string) error {
	switch r.Mode {
	case RetryModeFixed, RetryModeExponential:
	default:
		return fmt.Errorf("%s: mode %q is not valid (use %q or %q)", where, r.Mode, RetryModeFixed, RetryModeExponential)
	}
	if r.MaxRetries != nil && *r.MaxRetries < -1 {
		return fmt.Errorf("%s: maxRetries %d is not valid (use -1 for no limit, 0 for no retries, or a positive number)", where, *r.MaxRetries)
	}
	if r.BaseMs < 0 {
		return fmt.Errorf("%s: baseMs %d is not valid (use 1 or more)", where, r.BaseMs)
	}
	if r.MaxDelayMs < 0 {
		return fmt.Errorf("%s: maxDelayMs %d is not valid (use 1 or more)", where, r.MaxDelayMs)
	}
	if r.Mode == RetryModeExponential && r.MaxDelayMs < r.BaseMs {
		return fmt.Errorf("%s: maxDelayMs %d is less than baseMs %d", where, r.MaxDelayMs, r.BaseMs)
	}
	return nil
}

// WebSearchConfig is the webSearch settings block.
type WebSearchConfig struct {
	Backend       string `json:"backend"`
	BaseURL       string `json:"baseURL"`
	MaxResults    int    `json:"maxResults,omitempty"`
	FetchMaxBytes int    `json:"fetchMaxBytes,omitempty"`
}

// Effective returns a copy with zero MaxResults and FetchMaxBytes replaced
// by their defaults.
func (w WebSearchConfig) Effective() WebSearchConfig {
	if w.MaxResults == 0 {
		w.MaxResults = DefaultWebMaxResults
	}
	if w.FetchMaxBytes == 0 {
		w.FetchMaxBytes = DefaultWebFetchMaxBytes
	}
	return w
}

// Validate checks that the backend is supported and baseURL is an http(s) URL
// with a host.
func (w WebSearchConfig) Validate() error {
	if w.Backend != "searxng" {
		return fmt.Errorf("webSearch.backend must be \"searxng\", got %q", w.Backend)
	}
	u, err := url.Parse(w.BaseURL)
	if err != nil {
		return fmt.Errorf("webSearch.baseURL is invalid: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("webSearch.baseURL must start with http:// or https://, got %q", w.BaseURL)
	}
	if u.Host == "" {
		return fmt.Errorf("webSearch.baseURL has no host: %q", w.BaseURL)
	}
	return nil
}

// layer is one settings file decoded as a JSON object. Nil means the file
// is missing.
type layer map[string]json.RawMessage

// has reports whether the layer sets key to a non-null value.
func (l layer) has(key string) bool {
	raw, ok := l[key]
	return ok && !isNull(raw)
}

// readLayer reads the settings file at path. A missing file (or an empty
// path) returns a nil layer and no error. Any other read error, malformed
// JSON, or a value of the wrong type returns an error naming the path.
func readLayer(path string) (layer, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return parseLayer(data, path)
}

// parseLayer decodes data as a settings layer. name is used in errors.
func parseLayer(data []byte, name string) (layer, error) {
	var l layer
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", name, err)
	}
	var check Settings
	if err := json.Unmarshal(data, &check); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", name, err)
	}
	return l, nil
}

// mergeObjects returns base with the keys of over laid on top. When both
// values are JSON objects they are merged the same way, key by key, so a
// project file overrides only the fields it sets. Any other value in over
// replaces the base value, including 0, "" and false. A null value in over
// counts as not set.
func mergeObjects(base, over map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		if isNull(v) {
			continue
		}
		if b, ok := out[k]; ok && isObject(b) && isObject(v) {
			var bm, vm map[string]json.RawMessage
			if json.Unmarshal(b, &bm) == nil && json.Unmarshal(v, &vm) == nil {
				if merged, err := json.Marshal(mergeObjects(bm, vm)); err == nil {
					out[k] = merged
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}

func isNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

func isObject(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '{'
}

// Load reads globalPath (the user layer) and projectPath (the project layer)
// and merges them. A project file overrides only the keys it sets, including
// keys set to 0, "" or false. Objects (modelConfig entries, webSearch,
// autoMode, theme) are merged field by field. Missing files are skipped.
func Load(globalPath, projectPath string) (Settings, error) {
	global, err := readLayer(globalPath)
	if err != nil {
		return Settings{}, err
	}
	return loadWithGlobal(global, globalPath, projectPath)
}

// loadWithGlobal merges the global layer (named globalName in errors) with
// the project file at projectPath, then decodes and checks the result.
func loadWithGlobal(global layer, globalName, projectPath string) (Settings, error) {
	project, err := readLayer(projectPath)
	if err != nil {
		return Settings{}, err
	}
	data, err := json.Marshal(mergeObjects(global, project))
	if err != nil {
		return Settings{}, err
	}
	// Keys that neither file sets keep these values.
	s := Settings{AutoCompact: true}
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("merge %s and %s: %w", globalName, projectPath, err)
	}
	if s.ModelConfig == nil {
		s.ModelConfig = make(map[string]ModelConfig)
	}
	if err := s.validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// validate checks the merged settings: every model config needs a
// contextWindow, autoCompactMode must be a known mode, and the retry,
// timeout and autoMode limits must be valid.
func (s Settings) validate() error {
	names := make([]string, 0, len(s.ModelConfig))
	for name := range s.ModelConfig {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		mc := s.ModelConfig[name]
		if mc.ContextWindow <= 0 {
			return fmt.Errorf("model config %q: contextWindow is required (the model's context window in tokens)", name)
		}
		for _, t := range []struct {
			field string
			v     int
		}{{"headerTimeoutMs", mc.HeaderTimeoutMs}, {"idleTimeoutMs", mc.IdleTimeoutMs}} {
			if t.v < 0 {
				return fmt.Errorf("model config %q: %s %d is not valid (use 0 for the default, or more)", name, t.field, t.v)
			}
		}
		if mc.ChatTemplateEnableThinking && mc.Wire != WireOpenAI {
			return fmt.Errorf("model config %q: chatTemplateEnableThinking applies only to the openai wire", name)
		}
		where := fmt.Sprintf("model config %q retry", name)
		if err := EffectiveRetry(s.Retry, mc.Retry).Validate(where); err != nil {
			return err
		}
	}
	if err := EffectiveRetry(s.Retry, nil).Validate("retry"); err != nil {
		return err
	}
	if n := s.MaxClassifierRetries(); n < 0 {
		return fmt.Errorf("autoMode.maxClassifierRetries %d is not valid (use 0 or more)", n)
	}
	if s.AutoMode != nil {
		for _, f := range []struct {
			field string
			v     int
		}{{"maxTokens", s.AutoMode.MaxTokens}, {"timeoutMs", s.AutoMode.TimeoutMs}} {
			if f.v < 0 {
				return fmt.Errorf("autoMode.%s %d is not valid (use 0 for the default, or more)", f.field, f.v)
			}
		}
	}
	switch s.AutoCompactMode {
	case "", CompactModePercentage, CompactModeLeftover:
	default:
		return fmt.Errorf("autoCompactMode %q is not valid (use %q or %q)",
			s.AutoCompactMode, CompactModePercentage, CompactModeLeftover)
	}
	return nil
}

// Auto-compaction trigger modes.
const (
	CompactModePercentage = "percentage"
	CompactModeLeftover   = "leftover"
)

// Compaction holds the auto-compaction settings with defaults applied.
type Compaction struct {
	Enabled    bool
	Mode       string
	TriggerPct float64
	Leftover   int
	Prompt     string // empty means the built-in prompt
}

// Compaction returns the auto-compaction settings of s. An empty mode and
// a zero or negative pct or leftover get their defaults.
func (s Settings) Compaction() Compaction {
	c := Compaction{
		Enabled:    s.AutoCompact,
		Mode:       s.AutoCompactMode,
		TriggerPct: s.AutoCompactPct,
		Leftover:   s.AutoCompactLeftover,
		Prompt:     s.AutoCompactPrompt,
	}
	if c.Mode == "" {
		c.Mode = CompactModePercentage
	}
	if c.TriggerPct <= 0 {
		c.TriggerPct = DefaultAutoCompactPct
	}
	if c.Leftover <= 0 {
		c.Leftover = DefaultAutoCompactLeftover
	}
	return c
}

// ResolveAPIKey returns the API key for the given model config.
// A literal APIKey field takes precedence over APIKeyEnv. With neither set it
// returns an empty key and no error: the client then sends no auth header,
// which suits local servers. When APIKeyEnv names a variable that is unset or
// empty, it returns ErrAPIKeyEnvNotSet, since that is most likely a typo or a
// missing export.
func ResolveAPIKey(e ModelConfig) (string, error) {
	if e.APIKey != "" {
		return e.APIKey, nil
	}
	if e.APIKeyEnv == "" {
		return "", nil
	}
	if val := os.Getenv(e.APIKeyEnv); val != "" {
		return val, nil
	}
	return "", fmt.Errorf("%w: %s (named by apiKeyEnv)", ErrAPIKeyEnvNotSet, e.APIKeyEnv)
}

// DefaultGlobalPath returns the canonical global settings path:
// <home>/.gohome/settings.json
func DefaultGlobalPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gohome", "settings.json"), nil
}

// DefaultProjectPath returns the settings path relative to cwd:
// <cwd>/.gohome/settings.json
func DefaultProjectPath(cwd string) string {
	return filepath.Join(cwd, ".gohome", "settings.json")
}

// Source identifies where a setting value came from.
type Source string

const (
	SourceGlobal  Source = "global"
	SourceProject Source = "project"
	SourceDefault Source = "default"
)

// AnnotatedSettings wraps merged Settings with provenance info for each field.
type AnnotatedSettings struct {
	Settings
	GlobalPath   string
	ProjectPath  string
	Sources      map[string]Source
	ModelSources map[string]Source
}

// annotatedKeys are the settings whose source LoadAnnotated reports.
var annotatedKeys = []string{
	"defaultModel", "systemPrompt", "shellTimeoutMs", "maxShellTimeoutMs",
	"shellAllowCdOutsideProject",
	"contextWarnPct", "contextCritPct", "retry", "renderThrottleMs",
	"autoCompact", "autoCompactMode", "autoCompactPct", "autoCompactLeftover",
	"autoCompactPrompt", "cacheSudoPassword", "webSearch", "autoMode",
}

// LoadAnnotated loads global and project settings, merges them, and returns
// an AnnotatedSettings that records which source provided each value. A key
// is from the project when the project file sets it, else from the global
// file when that sets it, else a default. For webSearch, autoMode and model
// configs, a project that sets some fields counts as the source.
func LoadAnnotated(globalPath, projectPath string) (AnnotatedSettings, error) {
	merged, err := Load(globalPath, projectPath)
	if err != nil {
		return AnnotatedSettings{}, err
	}
	global, _ := readLayer(globalPath)
	project, _ := readLayer(projectPath)

	sourceOf := func(has func(layer) bool) Source {
		switch {
		case has(project):
			return SourceProject
		case has(global):
			return SourceGlobal
		}
		return SourceDefault
	}

	sources := make(map[string]Source, len(annotatedKeys))
	for _, key := range annotatedKeys {
		sources[key] = sourceOf(func(l layer) bool { return l.has(key) })
	}

	// modelSet reports whether layer l sets model config name.
	modelSet := func(l layer, name string) bool {
		var m layer
		if l.has("modelConfig") {
			_ = json.Unmarshal(l["modelConfig"], &m)
		}
		return m.has(name)
	}
	modelSources := make(map[string]Source, len(merged.ModelConfig))
	for name := range merged.ModelConfig {
		modelSources[name] = sourceOf(func(l layer) bool { return modelSet(l, name) })
	}

	return AnnotatedSettings{
		Settings:     merged,
		GlobalPath:   globalPath,
		ProjectPath:  projectPath,
		Sources:      sources,
		ModelSources: modelSources,
	}, nil
}
