package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// FieldKind is how the editor shows and edits a field.
type FieldKind int

const (
	FieldInt      FieldKind = iota // JSON number, whole
	FieldFloat                     // JSON number
	FieldText                      // text
	FieldBool                      // on or off
	FieldChoice                    // one of Choices; left and right cycle
	FieldSecret                    // masked text
	FieldModelRef                  // a model config name; left and right cycle the merged names
	FieldColor                     // preset or hex; left and right cycle Choices
	FieldExternal                  // list, map or long text; edited in $EDITOR
)

// Field describes one setting.
type Field struct {
	// Path is the key path. Top-level fields: from the settings root. Model
	// fields: inside modelConfig.<name>.
	Path    []string
	Label   string // shown name, e.g. "retry.baseMs"
	Group   string // heading, e.g. "SHELL"
	Kind    FieldKind
	Choices []string
	Default string // shown when nothing sets it
	Restart bool   // applies only after a restart
	Wires   []Wire // model fields only; nil means both wires
	// Check runs on the parsed value. s is the merged settings with the
	// pending value applied; model names the model config for model fields
	// and is empty for top-level fields. A nil error means valid.
	Check func(v json.RawMessage, s Settings, model string) error
	// Warn returns a warning that does not block, or "".
	Warn func(v json.RawMessage, s Settings, model string, env func(string) string) string
	// Applies reports whether the field has any effect given s, and why not.
	Applies func(s Settings, model string) (ok bool, why string)
}

// Parse turns the text typed for the field into a JSON value. It checks the
// kind only; use Check for the rest.
func (f Field) Parse(input string) (json.RawMessage, error) {
	input = strings.TrimSpace(input)
	switch f.Kind {
	case FieldInt:
		n, err := strconv.Atoi(input)
		if err != nil {
			return nil, fmt.Errorf("%q is not a whole number", input)
		}
		return json.Marshal(n)
	case FieldFloat:
		n, err := strconv.ParseFloat(input, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a number", input)
		}
		return json.Marshal(n)
	case FieldBool:
		switch strings.ToLower(input) {
		case "on", "true", "yes":
			return json.RawMessage("true"), nil
		case "off", "false", "no":
			return json.RawMessage("false"), nil
		}
		return nil, fmt.Errorf("%q is not on or off", input)
	case FieldChoice:
		if !slices.Contains(f.Choices, input) {
			return nil, fmt.Errorf("%q is not one of: %s", input, strings.Join(f.Choices, ", "))
		}
		return json.Marshal(input)
	case FieldExternal:
		return nil, errors.New("edit this value in $EDITOR")
	}
	return json.Marshal(input)
}

// Format returns the value as shown in the editor. A secret is masked and an
// external value is a one-line summary.
func (f Field) Format(v json.RawMessage) string {
	if len(v) == 0 || isNull(v) {
		return ""
	}
	switch f.Kind {
	case FieldSecret:
		return "••••••"
	case FieldBool:
		var b bool
		if json.Unmarshal(v, &b) == nil && b {
			return "on"
		}
		return "off"
	case FieldExternal:
		return formatExternal(f, v)
	case FieldInt, FieldFloat:
		return string(v)
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	return string(v)
}

func formatExternal(f Field, v json.RawMessage) string {
	switch f.Label {
	case "systemPrompt":
		var c SystemPromptConfig
		if json.Unmarshal(v, &c) != nil {
			return "(invalid)"
		}
		return SystemPromptSummary(&c)
	case "headers":
		var m map[string]string
		_ = json.Unmarshal(v, &m)
		return fmt.Sprintf("%d set", len(m))
	case "skills.disabled":
		var l []string
		_ = json.Unmarshal(v, &l)
		return fmt.Sprintf("%d disabled", len(l))
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return string(v)
	}
	if r := []rune(s); len(r) > 30 {
		return string(r[:30]) + "…"
	}
	return s
}

// SystemPromptSummary lists the system prompt sections that the settings
// change, in prompt order, or "(defaults)" when none are changed.
func SystemPromptSummary(c *SystemPromptConfig) string {
	if c == nil {
		return "(defaults)"
	}
	var parts []string
	for _, f := range []struct {
		name string
		v    *string
	}{{"identity", c.Identity}, {"tools", c.Tools}, {"style", c.Style}} {
		if f.v == nil {
			continue
		}
		if *f.v == "" {
			parts = append(parts, f.name+" (removed)")
		} else {
			parts = append(parts, f.name)
		}
	}
	if c.Environment != nil && !*c.Environment {
		parts = append(parts, "environment (removed)")
	}
	if c.Append != nil && *c.Append != "" {
		parts = append(parts, "append")
	}
	if len(parts) == 0 {
		return "(defaults)"
	}
	return strings.Join(parts, ", ")
}

// RestartChanges returns the labels of the restart-only fields whose merged
// value differs between old and new.
func RestartChanges(old, new Settings) []string {
	o, n := settingsObject(old), settingsObject(new)
	var out []string
	for _, f := range SettingsFields() {
		if !f.Restart {
			continue
		}
		a, _ := Lookup(o, f.Path)
		b, _ := Lookup(n, f.Path)
		if !bytes.Equal(a, b) {
			out = append(out, f.Label)
		}
	}
	return out
}

func settingsObject(s Settings) map[string]json.RawMessage {
	data, _ := json.Marshal(s)
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(data, &obj)
	return obj
}

// Check helpers.

func asInt(v json.RawMessage) (int, error) {
	var n int
	if err := json.Unmarshal(v, &n); err != nil {
		return 0, errors.New("must be a whole number")
	}
	return n, nil
}

func asFloat(v json.RawMessage) (float64, error) {
	var n float64
	if err := json.Unmarshal(v, &n); err != nil {
		return 0, errors.New("must be a number")
	}
	return n, nil
}

func asString(v json.RawMessage) string {
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}

// minInt checks a whole number of at least n.
func minInt(n int) func(json.RawMessage, Settings, string) error {
	return func(v json.RawMessage, _ Settings, _ string) error {
		x, err := asInt(v)
		if err != nil {
			return err
		}
		if x < n {
			return fmt.Errorf("must be %d or more", n)
		}
		return nil
	}
}

// pctOrDefault returns p, or def when p is not set.
func pctOrDefault(p, def float64) float64 {
	if p <= 0 {
		return def
	}
	return p
}

func checkPct(upperOpen bool) func(json.RawMessage, Settings, string) error {
	return func(v json.RawMessage, _ Settings, _ string) error {
		x, err := asFloat(v)
		if err != nil {
			return err
		}
		if x <= 0 || x > 1 || (upperOpen && x == 1) {
			if upperOpen {
				return errors.New("must be above 0 and below 1")
			}
			return errors.New("must be above 0 and at most 1")
		}
		return nil
	}
}

func checkModelRef(v json.RawMessage, s Settings, _ string) error {
	name := asString(v)
	if _, ok := s.ModelConfig[name]; !ok {
		return fmt.Errorf("%q is not a model config", name)
	}
	return nil
}

func compactOn(s Settings, _ string) (bool, string) {
	if !s.AutoCompact {
		return false, "autoCompact is off"
	}
	return true, ""
}

func compactMode(mode string) func(Settings, string) (bool, string) {
	return func(s Settings, _ string) (bool, string) {
		cur := s.AutoCompactMode
		if cur == "" {
			cur = CompactModePercentage
		}
		if cur != mode {
			return false, "only used in " + mode + " mode"
		}
		return true, ""
	}
}

func webOn(s Settings, _ string) (bool, string) {
	if s.WebSearch == nil || s.WebSearch.Backend == "" {
		return false, "webSearch.backend is not set"
	}
	return true, ""
}

// effRetry returns the effective retry settings for model, or the global
// ones when model is empty.
func effRetry(s Settings, model string) RetryConfig {
	var m *RetryConfig
	if model != "" {
		m = s.ModelConfig[model].Retry
	}
	return EffectiveRetry(s.Retry, m)
}

func retryFields(group string, model bool) []Field {
	d := func(x string) string {
		if model {
			return "inherits"
		}
		return x
	}
	return []Field{
		{Path: []string{"retry", "mode"}, Label: "retry.mode", Group: group, Kind: FieldChoice,
			Choices: []string{RetryModeExponential, RetryModeFixed}, Default: d("exponential")},
		{Path: []string{"retry", "maxRetries"}, Label: "retry.maxRetries", Group: group, Kind: FieldInt,
			Default: d("3"), Check: minInt(-1)},
		{Path: []string{"retry", "baseMs"}, Label: "retry.baseMs", Group: group, Kind: FieldInt,
			Default: d("250"), Check: minInt(1)},
		{Path: []string{"retry", "maxDelayMs"}, Label: "retry.maxDelayMs", Group: group, Kind: FieldInt,
			Default: d("30000"),
			Check: func(v json.RawMessage, s Settings, m string) error {
				x, err := asInt(v)
				if err != nil {
					return err
				}
				if base := effRetry(s, m).BaseMs; x < base {
					return fmt.Errorf("must be %d or more (retry.baseMs)", base)
				}
				return nil
			},
			Applies: func(s Settings, m string) (bool, string) {
				if effRetry(s, m).Mode != RetryModeExponential {
					return false, "only used in exponential mode"
				}
				return true, ""
			}},
	}
}

// SettingsFields returns the top-level fields in display order.
func SettingsFields() []Field {
	pct := func(label string, def string, cmp func(v float64, s Settings) error) Field {
		return Field{Path: []string{label}, Label: label, Group: "CONTEXT", Kind: FieldFloat, Default: def,
			Check: func(v json.RawMessage, s Settings, m string) error {
				if err := checkPct(false)(v, s, m); err != nil {
					return err
				}
				x, _ := asFloat(v)
				return cmp(x, s)
			}}
	}
	fs := []Field{
		{Path: []string{"defaultModel"}, Label: "defaultModel", Group: "GENERAL", Kind: FieldModelRef,
			Default: "none", Check: checkModelRef},
		{Path: []string{"cacheSudoPassword"}, Label: "cacheSudoPassword", Group: "GENERAL", Kind: FieldBool, Default: "off"},

		{Path: []string{"shellTimeoutMs"}, Label: "shellTimeoutMs", Group: "SHELL", Kind: FieldInt,
			Default: "120000", Restart: true, Check: minInt(1)},
		{Path: []string{"maxShellTimeoutMs"}, Label: "maxShellTimeoutMs", Group: "SHELL", Kind: FieldInt,
			Default: "600000", Restart: true, Check: minInt(1)},
		{Path: []string{"shellAllowCdOutsideProject"}, Label: "shellAllowCdOutsideProject", Group: "SHELL",
			Kind: FieldBool, Default: "off", Restart: true},

		pct("contextWarnPct", "0.80", func(x float64, s Settings) error {
			crit := pctOrDefault(s.ContextCritPct, DefaultContextCritPct)
			if x >= crit {
				return fmt.Errorf("must be below contextCritPct (%.2f)", crit)
			}
			return nil
		}),
		pct("contextCritPct", "0.95", func(x float64, s Settings) error {
			warn := pctOrDefault(s.ContextWarnPct, DefaultContextWarnPct)
			if x <= warn {
				return fmt.Errorf("must be above contextWarnPct (%.2f)", warn)
			}
			return nil
		}),
		{Path: []string{"renderThrottleMs"}, Label: "renderThrottleMs", Group: "CONTEXT", Kind: FieldInt,
			Default: "16", Check: minInt(0)},

		{Path: []string{"autoCompact"}, Label: "autoCompact", Group: "COMPACTION", Kind: FieldBool,
			Default: "on", Restart: true},
		{Path: []string{"autoCompactMode"}, Label: "autoCompactMode", Group: "COMPACTION", Kind: FieldChoice,
			Choices: []string{CompactModePercentage, CompactModeLeftover}, Default: CompactModePercentage,
			Restart: true, Applies: compactOn},
		{Path: []string{"autoCompactPct"}, Label: "autoCompactPct", Group: "COMPACTION", Kind: FieldFloat,
			Default: "0.80", Restart: true, Check: checkPct(true), Applies: compactMode(CompactModePercentage)},
		{Path: []string{"autoCompactLeftover"}, Label: "autoCompactLeftover", Group: "COMPACTION", Kind: FieldInt,
			Default: "32000", Restart: true, Check: minInt(1), Applies: compactMode(CompactModeLeftover)},
		{Path: []string{"autoCompactPrompt"}, Label: "autoCompactPrompt", Group: "COMPACTION", Kind: FieldExternal,
			Default: "default", Restart: true},
	}
	fs = append(fs, retryFields("RETRY", false)...)
	fs = append(fs,
		Field{Path: []string{"autoMode", "model"}, Label: "autoMode.model", Group: "AUTO MODE", Kind: FieldModelRef,
			Default: "active model", Restart: true, Check: checkModelRef},
		Field{Path: []string{"autoMode", "maxClassifierRetries"}, Label: "autoMode.maxClassifierRetries", Group: "AUTO MODE",
			Kind: FieldInt, Default: "1", Restart: true, Check: minInt(0)},
		Field{Path: []string{"autoMode", "maxTokens"}, Label: "autoMode.maxTokens", Group: "AUTO MODE",
			Kind: FieldInt, Default: "512", Restart: true, Check: minInt(0)},
		Field{Path: []string{"autoMode", "timeoutMs"}, Label: "autoMode.timeoutMs", Group: "AUTO MODE",
			Kind: FieldInt, Default: "30000", Restart: true, Check: minInt(0)},

		Field{Path: []string{"webSearch", "backend"}, Label: "webSearch.backend", Group: "WEB SEARCH", Kind: FieldChoice,
			Choices: []string{"searxng"}, Default: "off", Restart: true},
		Field{Path: []string{"webSearch", "baseURL"}, Label: "webSearch.baseURL", Group: "WEB SEARCH", Kind: FieldText,
			Default: "none", Restart: true, Applies: webOn,
			Check: func(v json.RawMessage, _ Settings, _ string) error {
				return WebSearchConfig{Backend: "searxng", BaseURL: asString(v)}.Validate()
			}},
		Field{Path: []string{"webSearch", "maxResults"}, Label: "webSearch.maxResults", Group: "WEB SEARCH", Kind: FieldInt,
			Default: "5", Restart: true, Check: minInt(0), Applies: webOn},
		Field{Path: []string{"webSearch", "fetchMaxBytes"}, Label: "webSearch.fetchMaxBytes", Group: "WEB SEARCH", Kind: FieldInt,
			Default: "50000", Restart: true, Check: minInt(0), Applies: webOn},

		// Choices are filled in by the TUI from the style presets, which
		// also checks the values.
		Field{Path: []string{"theme", "selection"}, Label: "theme.selection", Group: "THEME", Kind: FieldColor, Default: "navy"},
		Field{Path: []string{"theme", "inlineCodeHighlights"}, Label: "theme.inlineCodeHighlights", Group: "THEME",
			Kind: FieldColor, Default: "gray"},

		Field{Path: []string{"systemPrompt"}, Label: "systemPrompt", Group: "SYSTEM PROMPT", Kind: FieldExternal,
			Default: "defaults", Restart: true},

		Field{Path: []string{"skills", "enabled"}, Label: "skills.enabled", Group: "SKILLS", Kind: FieldBool,
			Default: "on", Restart: true},
		Field{Path: []string{"skills", "reattachOnCompact"}, Label: "skills.reattachOnCompact", Group: "SKILLS",
			Kind: FieldBool, Default: "off", Restart: true},
		Field{Path: []string{"skills", "disabled"}, Label: "skills.disabled", Group: "SKILLS", Kind: FieldExternal,
			Default: "none", Restart: true},
	)
	return fs
}

// ModelFields returns the fields inside a modelConfig entry in display order.
func ModelFields() []Field {
	anth, oai := []Wire{WireAnthropic}, []Wire{WireOpenAI}
	f := func(label, group string, kind FieldKind) Field {
		return Field{Path: []string{label}, Label: label, Group: group, Kind: kind}
	}
	wire := f("wire", "CONNECTION", FieldChoice)
	wire.Choices = []string{string(WireAnthropic), string(WireOpenAI)}

	baseURL := f("baseURL", "CONNECTION", FieldText)
	baseURL.Check = func(v json.RawMessage, _ Settings, _ string) error {
		raw := asString(v)
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("must be an http:// or https:// URL with a host, got %q", raw)
		}
		return nil
	}

	apiKeyEnv := f("apiKeyEnv", "CONNECTION", FieldText)
	apiKeyEnv.Warn = func(v json.RawMessage, _ Settings, _ string, env func(string) string) string {
		if name := asString(v); name != "" && env(name) == "" {
			return "not set in this environment"
		}
		return ""
	}

	modelName := f("modelName", "CONNECTION", FieldText)
	modelName.Check = func(v json.RawMessage, _ Settings, _ string) error {
		if strings.TrimSpace(asString(v)) == "" {
			return errors.New("must not be empty")
		}
		return nil
	}

	ctxWin := f("contextWindow", "CONNECTION", FieldInt)
	ctxWin.Check = minInt(1)
	ctxWin.Warn = func(v json.RawMessage, _ Settings, _ string, _ func(string) string) string {
		if n, err := asInt(v); err == nil && n > 0 && n < 128000 {
			return "below 128k (ADR-025)"
		}
		return ""
	}

	maxTokens := f("maxTokens", "OUTPUT", FieldInt)
	maxTokens.Default = "16384"
	maxTokens.Check = minInt(0)
	mtf := f("maxTokensField", "OUTPUT", FieldChoice)
	mtf.Choices = []string{MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletionTokens}
	mtf.Default = MaxTokensFieldMaxTokens
	mtf.Wires = oai

	thinking := f("thinking", "THINKING", FieldChoice)
	thinking.Choices = []string{"off", "adaptive", "budget"}
	thinking.Default = "adaptive"
	budget := f("thinkingBudget", "THINKING", FieldInt)
	budget.Wires = anth
	budget.Default = "10240"
	budget.Check = func(_ json.RawMessage, s Settings, m string) error {
		_, _, err := ResolveThinking(m, s.ModelConfig[m])
		return err
	}
	budget.Applies = func(s Settings, m string) (bool, string) {
		mode, _, err := ResolveThinking(m, s.ModelConfig[m])
		if err == nil && mode != "budget" {
			return false, "only used when thinking is budget"
		}
		return true, ""
	}
	effort := f("reasoningEffort", "THINKING", FieldChoice)
	effort.Choices = []string{"low", "medium", "high"}
	effort.Default = "none"

	cache := f("promptCache", "ADVANCED", FieldBool)
	cache.Wires = anth
	cache.Default = "off"
	tmpl := f("chatTemplateEnableThinking", "ADVANCED", FieldBool)
	tmpl.Wires = oai
	tmpl.Default = "off"
	headers := f("headers", "ADVANCED", FieldExternal)
	headers.Default = "none"

	timeout := func(label string) Field {
		t := f(label, "ADVANCED", FieldInt)
		t.Default = "300000"
		t.Check = minInt(0)
		return t
	}

	fs := []Field{wire, baseURL, f("apiKey", "CONNECTION", FieldSecret), apiKeyEnv, modelName, ctxWin,
		maxTokens, mtf, thinking, budget, effort, cache, tmpl, headers}
	fs = append(fs, retryFields("ADVANCED", true)...)
	return append(fs, timeout("headerTimeoutMs"), timeout("idleTimeoutMs"))
}
