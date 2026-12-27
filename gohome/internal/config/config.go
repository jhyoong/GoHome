// Package config loads and merges settings files.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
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
	return atKey(fmt.Errorf("model config %q: unknown maxTokensField %q (use %q or %q)",
		name, cfg.MaxTokensField, MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens),
		"modelConfig", name, "maxTokensField")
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

	sources *sources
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
	RetryModeFixed       = common.RetryModeFixed
	RetryModeExponential = common.RetryModeExponential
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

func (r RetryConfig) validate(where string, at ...string) error {
	bad := func(key, format string, args ...any) error {
		return atKey(fmt.Errorf(where+": "+format, args...), append(slices.Clone(at), key)...)
	}
	switch r.Mode {
	case RetryModeFixed, RetryModeExponential:
	default:
		return bad("mode", "mode %q is not valid (use %q or %q)", r.Mode, RetryModeFixed, RetryModeExponential)
	}
	if r.MaxRetries != nil && *r.MaxRetries < -1 {
		return bad("maxRetries", "maxRetries %d is not valid (use -1 for no limit, 0 for no retries, or a positive number)", *r.MaxRetries)
	}
	if r.BaseMs < 0 {
		return bad("baseMs", "baseMs %d is not valid (use 1 or more)", r.BaseMs)
	}
	if r.MaxDelayMs < 0 {
		return bad("maxDelayMs", "maxDelayMs %d is not valid (use 1 or more)", r.MaxDelayMs)
	}
	if r.Mode == RetryModeExponential && r.MaxDelayMs < r.BaseMs {
		err := bad("maxDelayMs", "maxDelayMs %d is less than baseMs %d", r.MaxDelayMs, r.BaseMs)
		return atKey(err, append(slices.Clone(at), "baseMs")...)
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
		return atKey(fmt.Errorf("webSearch.backend must be \"searxng\", got %q", w.Backend), "webSearch", "backend")
	}
	if err := ValidateBaseURL(w.BaseURL); err != nil {
		return atKey(fmt.Errorf("webSearch.baseURL: %w", err), "webSearch", "baseURL")
	}
	return nil
}

func (s Settings) CheckWebSearch() error {
	if s.WebSearch == nil {
		return nil
	}
	return s.nameFile(s.WebSearch.Validate())
}

func readLayer(path string) (map[string]json.RawMessage, error) {
	if path == "" {
		return nil, nil
	}
	data, obj, err := ReadRawObject(path)
	if err != nil {
		return nil, err
	}
	if len(obj) == 0 {
		return nil, nil
	}
	return obj, checkTypes(path, data)
}

func checkTypes(name string, data []byte) error {
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("invalid JSON in %s: %w", name, err)
	}
	return nil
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

func merge(global map[string]json.RawMessage, globalName string, project map[string]json.RawMessage, projectName string, checkAutoModel bool) (Settings, error) {
	s, err := Decode(global, project)
	if err != nil {
		return Settings{}, fmt.Errorf("%s and %s: %w", globalName, projectName, err)
	}
	s.sources = &sources{{globalName, global}, {projectName, project}}
	if err := s.validate(checkAutoModel); err != nil {
		return Settings{}, s.nameFile(err)
	}
	return s, nil
}

func (s Settings) validate(checkAutoModel bool) error {
	if err := EffectiveRetry(s.Retry, nil).validate("retry", "retry"); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(s.ModelConfig)) {
		mc := s.ModelConfig[name]
		if mc.ContextWindow <= 0 {
			return atKey(fmt.Errorf("model config %q: contextWindow %w (the model's context window in tokens)", name, errRequired),
				"modelConfig", name, "contextWindow")
		}
		if mc.ChatTemplateEnableThinking && mc.Wire != WireOpenAI {
			return atKey(fmt.Errorf("model config %q: chatTemplateEnableThinking applies only to the openai wire", name),
				"modelConfig", name, "chatTemplateEnableThinking")
		}
		where := fmt.Sprintf("model config %q retry", name)
		if err := EffectiveRetry(s.Retry, mc.Retry).validate(where, "modelConfig", name, "retry"); err != nil {
			return err
		}
	}
	if s.AutoMode != nil && s.AutoMode.Model != "" && checkAutoModel {
		if _, ok := s.ModelConfig[s.AutoMode.Model]; !ok {
			return atKey(fmt.Errorf("autoMode.model %q is not a model config", s.AutoMode.Model), "autoMode", "model")
		}
	}
	switch s.AutoCompactMode {
	case "", CompactModePercentage, CompactModeLeftover:
	default:
		return atKey(fmt.Errorf("autoCompactMode %q is not valid (use %q or %q)",
			s.AutoCompactMode, CompactModePercentage, CompactModeLeftover), "autoCompactMode")
	}
	return s.checkFields()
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
	return "", fmt.Errorf("%w: %q (named by apiKeyEnv)", ErrAPIKeyEnvNotSet, e.APIKeyEnv)
}

func (s Settings) ModelAPIKey(name string) (string, error) {
	key, err := ResolveAPIKey(s.ModelConfig[name])
	if err != nil {
		err = fmt.Errorf("model config %q: %w", name, err)
	}
	return key, s.nameFile(atKey(err, "modelConfig", name, "apiKeyEnv"))
}

func DefaultGlobalPath(userHome string) string {
	return filepath.Join(userHome, ".gohome", "settings.json")
}

func DefaultProjectPath(cwd string) string {
	return filepath.Join(cwd, ".gohome", "settings.json")
}
