// Package config loads and merges settings files.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var ErrAPIKeyEnvNotSet = errors.New("API key environment variable is not set")

type Wire string

const (
	WireAnthropic Wire = "anthropic"
	WireOpenAI    Wire = "openai"
)

type ModelConfig struct {
	Wire          Wire   `json:"wire"`
	BaseURL       string `json:"baseURL"`
	APIKey        string `json:"apiKey,omitempty"`
	APIKeyEnv     string `json:"apiKeyEnv,omitempty"`
	ModelName     string `json:"modelName"`
	ContextWindow int    `json:"contextWindow,omitempty"`

	MaxTokens       int    `json:"maxTokens,omitempty"`
	MaxTokensField  string `json:"maxTokensField,omitempty"`
	PromptCache     bool   `json:"promptCache,omitempty"`
	Thinking        string `json:"thinking,omitempty"`
	ThinkingBudget  int    `json:"thinkingBudget,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`

	ChatTemplateEnableThinking bool `json:"chatTemplateEnableThinking,omitempty"`

	Headers map[string]string `json:"headers,omitempty"`

	Retry *RetryConfig `json:"retry,omitempty"`

	HeaderTimeoutMs int `json:"headerTimeoutMs,omitempty"`
	IdleTimeoutMs   int `json:"idleTimeoutMs,omitempty"`
}

const (
	MaxTokensFieldMaxTokens           = "max_tokens"
	MaxTokensFieldMaxCompletionTokens = "max_completion_tokens"
)

func ValidateMaxTokensField(name string, cfg ModelConfig) error {
	switch cfg.MaxTokensField {
	case "", MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens:
		return nil
	}
	return fmt.Errorf("model config %q: unknown maxTokensField %q (use %q or %q)",
		name, cfg.MaxTokensField, MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens)
}

type Settings struct {
	ModelConfig       map[string]ModelConfig `json:"modelConfig"`
	DefaultModel      string                 `json:"defaultModel,omitempty"`
	SystemPrompt      *SystemPromptConfig    `json:"systemPrompt,omitempty"`
	ShellTimeoutMs    int                    `json:"shellTimeoutMs,omitempty"`
	MaxShellTimeoutMs int                    `json:"maxShellTimeoutMs,omitempty"`

	ShellAllowCdOutsideProject bool    `json:"shellAllowCdOutsideProject,omitempty"`
	ContextWarnPct             float64 `json:"contextWarnPct,omitempty"`
	ContextCritPct             float64 `json:"contextCritPct,omitempty"`
	RenderThrottleMs           int     `json:"renderThrottleMs,omitempty"`

	Retry *RetryConfig `json:"retry,omitempty"`

	AutoCompact         bool    `json:"autoCompact,omitempty"`
	AutoCompactMode     string  `json:"autoCompactMode,omitempty"`
	AutoCompactPct      float64 `json:"autoCompactPct,omitempty"`
	AutoCompactLeftover int     `json:"autoCompactLeftover,omitempty"`
	AutoCompactPrompt   string  `json:"autoCompactPrompt,omitempty"`

	CacheSudoPassword bool `json:"cacheSudoPassword,omitempty"`

	WebSearch *WebSearchConfig `json:"webSearch,omitempty"`

	AutoMode *AutoModeConfig `json:"autoMode,omitempty"`

	Theme ThemeConfig `json:"theme,omitzero"`

	Skills *SkillsConfig `json:"skills,omitempty"`
}

type ThemeConfig struct {
	Selection            string `json:"selection,omitempty"`
	InlineCodeHighlights string `json:"inlineCodeHighlights,omitempty"`
}

type AutoModeConfig struct {
	Model                string `json:"model,omitempty"`
	MaxClassifierRetries *int   `json:"maxClassifierRetries,omitempty"`
	MaxTokens            int    `json:"maxTokens,omitempty"`
	TimeoutMs            int    `json:"timeoutMs,omitempty"`
}

func (s Settings) ClassifierMaxTokens() int {
	if s.AutoMode == nil || s.AutoMode.MaxTokens <= 0 {
		return DefaultAutoClassifierMaxTokens
	}
	return s.AutoMode.MaxTokens
}

func (s Settings) ClassifierTimeout() time.Duration {
	if s.AutoMode == nil || s.AutoMode.TimeoutMs <= 0 {
		return DefaultAutoClassifierTimeout
	}
	return time.Duration(s.AutoMode.TimeoutMs) * time.Millisecond
}

func (s Settings) MaxClassifierRetries() int {
	if s.AutoMode == nil || s.AutoMode.MaxClassifierRetries == nil {
		return DefaultMaxClassifierRetries
	}
	return *s.AutoMode.MaxClassifierRetries
}

const (
	RetryModeFixed       = "fixed"
	RetryModeExponential = "exponential"
)

type RetryConfig struct {
	Mode       string `json:"mode,omitempty"`
	MaxRetries *int   `json:"maxRetries,omitempty"`
	BaseMs     int    `json:"baseMs,omitempty"`
	MaxDelayMs int    `json:"maxDelayMs,omitempty"`
}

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

type WebSearchConfig struct {
	Backend       string `json:"backend"`
	BaseURL       string `json:"baseURL"`
	MaxResults    int    `json:"maxResults,omitempty"`
	FetchMaxBytes int    `json:"fetchMaxBytes,omitempty"`
}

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

type layer map[string]json.RawMessage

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

func mergeObjects(base, over map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(base)+len(over))
	maps.Copy(out, base)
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

func Load(globalPath, projectPath string) (Settings, error) {
	global, err := readLayer(globalPath)
	if err != nil {
		return Settings{}, err
	}
	project, err := readLayer(projectPath)
	if err != nil {
		return Settings{}, err
	}
	return merge(global, globalPath, project, projectPath, true)
}

func merge(global layer, globalName string, project layer, projectName string, checkAutoModel bool) (Settings, error) {
	data, err := json.Marshal(mergeObjects(global, project))
	if err != nil {
		return Settings{}, err
	}
	s := Settings{AutoCompact: true}
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("merge %s and %s: %w", globalName, projectName, err)
	}
	if s.ModelConfig == nil {
		s.ModelConfig = make(map[string]ModelConfig)
	}
	if err := s.validate(checkAutoModel); err != nil {
		return Settings{}, err
	}
	return s, nil
}

func (s Settings) validate(checkAutoModel bool) error {
	for _, name := range slices.Sorted(maps.Keys(s.ModelConfig)) {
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
		if m := s.AutoMode.Model; m != "" && checkAutoModel {
			if _, ok := s.ModelConfig[m]; !ok {
				return fmt.Errorf("autoMode.model %q is not a model config", m)
			}
		}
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

const (
	CompactModePercentage = "percentage"
	CompactModeLeftover   = "leftover"
)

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

func DefaultGlobalPath(userHome string) string {
	return filepath.Join(userHome, ".gohome", "settings.json")
}

func DefaultProjectPath(cwd string) string {
	return filepath.Join(cwd, ".gohome", "settings.json")
}
