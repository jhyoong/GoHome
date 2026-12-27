package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type FieldKind int

const (
	FieldInt FieldKind = iota
	FieldFloat
	FieldText
	FieldBool
	FieldChoice
	FieldSecret
	FieldModelRef
	FieldColor
	FieldExternal
)

type Field struct {
	Path    []string
	Label   string
	Group   string
	Kind    FieldKind
	Choices []string
	Default string
	Restart bool
	Wires   []Wire

	ErrorNamesKey bool

	Check   func(v json.RawMessage, s Settings, model string) error
	Warn    func(v json.RawMessage, s Settings, model string, env func(string) string) string
	Applies func(s Settings, model string) (ok bool, why string)
}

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

func (s Settings) checkFields() error {
	obj := settingsObject(s)
	if err := s.checkSet(SettingsFields(), obj, "", nil); err != nil {
		return err
	}
	fields := ModelFields()
	for _, name := range slices.Sorted(maps.Keys(s.ModelConfig)) {
		if err := s.checkSet(fields, obj, name, []string{"modelConfig", name}); err != nil {
			return err
		}
	}
	return nil
}

func (f Field) OnWire(w Wire) bool { return len(f.Wires) == 0 || slices.Contains(f.Wires, w) }

func (s Settings) checkSet(fields []Field, obj map[string]json.RawMessage, model string, at []string) error {
	for _, f := range fields {
		if f.Check == nil || f.Kind == FieldModelRef || !f.OnWire(s.ModelConfig[model].Wire) {
			continue
		}
		v, ok := Lookup(obj, slices.Concat(at, f.Path))
		if !ok || string(v) == `""` {
			continue
		}
		err := f.Check(v, s, model)
		switch {
		case err == nil:
		case f.ErrorNamesKey:
			return err
		case model != "":
			return atKey(fmt.Errorf("model config %q: %s: %w", model, f.Label, err), slices.Concat(at, f.Path)...)
		default:
			return atKey(fmt.Errorf("%s: %w", f.Label, err), f.Path...)
		}
	}
	return nil
}

func settingsObject(s Settings) map[string]json.RawMessage {
	data, _ := json.Marshal(s)
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(data, &obj)
	return obj
}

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
			Choices: []string{RetryModeExponential, RetryModeFixed}, Default: d(DefaultRetryMode)},
		{Path: []string{"retry", "maxRetries"}, Label: "retry.maxRetries", Group: group, Kind: FieldInt,
			Default: d(strconv.Itoa(DefaultRetryMaxRetries)), Check: minInt(-1)},
		{Path: []string{"retry", "baseMs"}, Label: "retry.baseMs", Group: group, Kind: FieldInt,
			Default: d(strconv.Itoa(DefaultRetryBaseMs)), Check: minInt(1)},
		{Path: []string{"retry", "maxDelayMs"}, Label: "retry.maxDelayMs", Group: group, Kind: FieldInt,
			Default: d(strconv.Itoa(DefaultRetryMaxDelayMs)),
			Check: func(v json.RawMessage, s Settings, m string) error {
				x, err := asInt(v)
				if err != nil {
					return err
				}
				if x < 1 {
					return errors.New("must be 1 or more")
				}
				r := effRetry(s, m)
				if base := r.BaseMs; r.Mode == RetryModeExponential && x < base {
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

func pctText(v float64) string { return fmt.Sprintf("%.2f", v) }

func msText(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }

func SettingsFields() []Field {
	pct := func(label string, def float64, cmp func(v float64, s Settings) error) Field {
		return Field{Path: []string{label}, Label: label, Group: "CONTEXT", Kind: FieldFloat, Default: pctText(def),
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
			Default: strconv.Itoa(DefaultShellTimeoutMs), Restart: true, Check: minInt(1)},
		{Path: []string{"maxShellTimeoutMs"}, Label: "maxShellTimeoutMs", Group: "SHELL", Kind: FieldInt,
			Default: strconv.Itoa(DefaultMaxShellTimeoutMs), Restart: true, Check: minInt(1)},
		{Path: []string{"shellAllowCdOutsideProject"}, Label: "shellAllowCdOutsideProject", Group: "SHELL",
			Kind: FieldBool, Default: "off", Restart: true},

		pct("contextWarnPct", DefaultContextWarnPct, func(x float64, s Settings) error {
			crit := pctOrDefault(s.ContextCritPct, DefaultContextCritPct)
			if x >= crit {
				return atKey(fmt.Errorf("must be below contextCritPct (%.2f)", crit), "contextCritPct")
			}
			return nil
		}),
		pct("contextCritPct", DefaultContextCritPct, func(x float64, s Settings) error {
			warn := pctOrDefault(s.ContextWarnPct, DefaultContextWarnPct)
			if x <= warn {
				return atKey(fmt.Errorf("must be above contextWarnPct (%.2f)", warn), "contextWarnPct")
			}
			return nil
		}),
		{Path: []string{"renderThrottleMs"}, Label: "renderThrottleMs", Group: "CONTEXT", Kind: FieldInt,
			Default: strconv.Itoa(DefaultRenderThrottleMs)},

		{Path: []string{"autoCompact"}, Label: "autoCompact", Group: "COMPACTION", Kind: FieldBool,
			Default: "on", Restart: true},
		{Path: []string{"autoCompactMode"}, Label: "autoCompactMode", Group: "COMPACTION", Kind: FieldChoice,
			Choices: []string{CompactModePercentage, CompactModeLeftover}, Default: CompactModePercentage,
			Restart: true, Applies: compactOn},
		{Path: []string{"autoCompactPct"}, Label: "autoCompactPct", Group: "COMPACTION", Kind: FieldFloat,
			Default: pctText(DefaultAutoCompactPct), Restart: true, Check: checkPct(true), Applies: compactMode(CompactModePercentage)},
		{Path: []string{"autoCompactLeftover"}, Label: "autoCompactLeftover", Group: "COMPACTION", Kind: FieldInt,
			Default: strconv.Itoa(DefaultAutoCompactLeftover), Restart: true, Check: minInt(1), Applies: compactMode(CompactModeLeftover)},
		{Path: []string{"autoCompactPrompt"}, Label: "autoCompactPrompt", Group: "COMPACTION", Kind: FieldExternal,
			Default: "default", Restart: true},
	}
	fs = append(fs, retryFields("RETRY", false)...)
	fs = append(fs,
		Field{Path: []string{"autoMode", "model"}, Label: "autoMode.model", Group: "AUTO MODE", Kind: FieldModelRef,
			Default: "active model", Restart: true, Check: checkModelRef},
		Field{Path: []string{"autoMode", "maxClassifierRetries"}, Label: "autoMode.maxClassifierRetries", Group: "AUTO MODE",
			Kind: FieldInt, Default: strconv.Itoa(DefaultMaxClassifierRetries), Restart: true, Check: minInt(0)},
		Field{Path: []string{"autoMode", "maxTokens"}, Label: "autoMode.maxTokens", Group: "AUTO MODE",
			Kind: FieldInt, Default: strconv.Itoa(DefaultAutoClassifierMaxTokens), Restart: true, Check: minInt(0)},
		Field{Path: []string{"autoMode", "timeoutMs"}, Label: "autoMode.timeoutMs", Group: "AUTO MODE",
			Kind: FieldInt, Default: msText(DefaultAutoClassifierTimeout), Restart: true, Check: minInt(0)},

		Field{Path: []string{"webSearch", "backend"}, Label: "webSearch.backend", Group: "WEB SEARCH", Kind: FieldChoice,
			Choices: []string{"searxng"}, Default: "off", Restart: true},
		Field{Path: []string{"webSearch", "baseURL"}, Label: "webSearch.baseURL", Group: "WEB SEARCH", Kind: FieldText,
			Default: "none", Restart: true, Applies: webOn,
			Check: func(v json.RawMessage, _ Settings, _ string) error {
				return ValidateBaseURL(asString(v))
			}},
		Field{Path: []string{"webSearch", "maxResults"}, Label: "webSearch.maxResults", Group: "WEB SEARCH", Kind: FieldInt,
			Default: strconv.Itoa(DefaultWebMaxResults), Restart: true, Check: minInt(0), Applies: webOn},
		Field{Path: []string{"webSearch", "fetchMaxBytes"}, Label: "webSearch.fetchMaxBytes", Group: "WEB SEARCH", Kind: FieldInt,
			Default: strconv.Itoa(DefaultWebFetchMaxBytes), Restart: true, Check: minInt(0), Applies: webOn},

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

func ValidateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("must be an http:// or https:// URL with a host, got %q", raw)
	}
	return nil
}

func ModelFields() []Field {
	anth, oai := []Wire{WireAnthropic}, []Wire{WireOpenAI}
	f := func(label, group string, kind FieldKind) Field {
		return Field{Path: []string{label}, Label: label, Group: group, Kind: kind}
	}
	wire := f("wire", "CONNECTION", FieldChoice)
	wire.Choices = []string{string(WireAnthropic), string(WireOpenAI)}

	baseURL := f("baseURL", "CONNECTION", FieldText)
	baseURL.Check = func(v json.RawMessage, _ Settings, _ string) error {
		return ValidateBaseURL(asString(v))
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
	maxTokens.Default = strconv.Itoa(DefaultMaxTokens)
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
	budget.Default = strconv.Itoa(DefaultThinkingBudget)
	budget.ErrorNamesKey = true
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

	timeout := func(label string, def time.Duration) Field {
		t := f(label, "ADVANCED", FieldInt)
		t.Default = msText(def)
		t.Check = minInt(0)
		return t
	}

	fs := []Field{wire, baseURL, f("apiKey", "CONNECTION", FieldSecret), apiKeyEnv, modelName, ctxWin,
		maxTokens, mtf, thinking, budget, effort, cache, tmpl, headers}
	fs = append(fs, retryFields("ADVANCED", true)...)
	return append(fs, timeout("headerTimeoutMs", common.DefaultResponseHeaderTimeout),
		timeout("idleTimeoutMs", common.DefaultIdleTimeout))
}
