package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// wizardStep names one wizard step.
type wizardStep string

const (
	wizardStepWire               wizardStep = "wire"
	wizardStepBaseURL            wizardStep = "baseURL"
	wizardStepKeySource          wizardStep = "keySource"
	wizardStepKeyValue           wizardStep = "keyValue"
	wizardStepModelName          wizardStep = "modelName"
	wizardStepContextWindow      wizardStep = "contextWindow"
	wizardStepMaxTokens          wizardStep = "maxTokens"
	wizardStepReasoningEffort    wizardStep = "reasoningEffort"
	wizardStepMaxTokensField     wizardStep = "maxTokensField"
	wizardStepThinking           wizardStep = "thinking"
	wizardStepThinkingBudget     wizardStep = "thinkingBudget"
	wizardStepPromptCache        wizardStep = "promptCache"
	wizardStepConfigName         wizardStep = "configName"
	wizardStepSudoCache          wizardStep = "sudoCache"
	wizardStepWebSearch          wizardStep = "webSearch"
	wizardStepWebSearchURL       wizardStep = "webSearchURL"
	wizardStepSystemPromptAppend wizardStep = "systemPromptAppend"
	wizardStepThemeSelection     wizardStep = "themeSelection"
	wizardStepThemeInlineCode    wizardStep = "themeInlineCode"
	wizardStepConfirm            wizardStep = "confirm"
	wizardStepDenylistOffer      wizardStep = "denylistOffer"
	wizardStepDenylistDone       wizardStep = "denylistDone"
)

// Select item values with a special meaning.
const (
	wizardInput = "__input" // switch the step to typed input
	wizardUnset = "__unset" // leave the setting out (use the default)
)

// WizardOptions configures a ConfigWizard.
type WizardOptions struct {
	// Path is the settings file to write. Empty means ~/.gohome/settings.json.
	Path string
	// ProjectPath is the project settings file, used to check that the
	// saved file loads together with it.
	ProjectPath string
	// Current is the global settings file read as a JSON object, the source
	// of "Keep current" values. Nil means none.
	Current map[string]json.RawMessage
	// Repair is set when the settings file failed to load.
	Repair *WizardRepair
}

// WizardRepair describes a settings file that failed to load.
type WizardRepair struct {
	LoadErr    error
	BackupPath string
}

// ConfigWizard walks the user through creating a model configuration and
// the common settings.
type ConfigWizard struct {
	opts       WizardOptions
	step       wizardStep
	onCancel   func()
	onSave     func(path string)
	outputPath string

	wire            string
	baseURL         string
	keySource       string // "env", "literal" or "none"
	keyValue        string
	modelName       string
	ctxWindow       int
	maxTokens       int    // 0 means the default
	reasoningEffort string // "" means not set
	maxTokensField  string // "" means the default (max_tokens)
	thinking        string // "" means adaptive (the default)
	thinkingBudget  int    // 0 means the default
	promptCache     bool
	configName      string
	sudoCache       bool
	webSearch       bool
	webSearchURL    string
	appendText      string // "" means no extra instructions
	themeSelection  string // "" means the default preset
	themeInlineCode string // "" means the default preset

	selectList *SelectListComponent
	textBuf    string
	textApply  func(string) error // set while the step takes typed input
	fromList   bool               // typed input was opened from the step's list
	group      string
	title      string
	prompt     string
	errMsg     string // shown under the prompt when a check or write fails
	dropped    []string
}

// Dropped returns the settings from a broken file that the last save could
// not keep, as dotted paths.
func (w *ConfigWizard) Dropped() []string { return w.dropped }

// NewConfigWizard creates a wizard starting at the wire-format selection step.
func NewConfigWizard(opts WizardOptions, onCancel func(), onSave func(path string)) *ConfigWizard {
	w := &ConfigWizard{
		opts:       opts,
		onCancel:   onCancel,
		onSave:     onSave,
		outputPath: opts.Path,
		step:       wizardStepWire,
	}
	if w.outputPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			w.outputPath = filepath.Join(home, ".gohome", "settings.json")
		}
	}
	w.buildStep()
	return w
}

// path returns the steps for the current choices, in order.
func (w *ConfigWizard) path() []wizardStep {
	p := []wizardStep{wizardStepWire, wizardStepBaseURL, wizardStepKeySource}
	if w.keySource != "none" {
		p = append(p, wizardStepKeyValue)
	}
	p = append(p, wizardStepModelName, wizardStepContextWindow, wizardStepMaxTokens)
	if w.wire == string(config.WireOpenAI) {
		p = append(p, wizardStepReasoningEffort, wizardStepMaxTokensField)
	} else {
		p = append(p, wizardStepThinking)
		if w.thinking == "budget" {
			p = append(p, wizardStepThinkingBudget)
		}
		p = append(p, wizardStepReasoningEffort, wizardStepPromptCache)
	}
	p = append(p, wizardStepConfigName, wizardStepSudoCache, wizardStepWebSearch)
	if w.webSearch {
		p = append(p, wizardStepWebSearchURL)
	}
	return append(p, wizardStepSystemPromptAppend, wizardStepThemeSelection, wizardStepThemeInlineCode,
		wizardStepConfirm, wizardStepDenylistOffer, wizardStepDenylistDone)
}

// stepIndex returns the index of s in the current path, or -1.
func (w *ConfigWizard) stepIndex(s wizardStep) int {
	for i, p := range w.path() {
		if p == s {
			return i
		}
	}
	return -1
}

// advance moves to the next step on the path.
func (w *ConfigWizard) advance() {
	p := w.path()
	if i := w.stepIndex(w.step); i >= 0 && i+1 < len(p) {
		w.step = p[i+1]
	}
	w.buildStep()
}

// back moves to the previous step, or cancels on the first step.
func (w *ConfigWizard) back() {
	i := w.stepIndex(w.step)
	if i <= 0 {
		w.onCancel()
		return
	}
	w.step = w.path()[i-1]
	w.buildStep()
}

// selectStep shows items. When the step has a current value, a "Keep
// current" item comes first. Picking wizardInput opens typed input with
// textPrompt and textApply. Any other item runs apply, which may return an
// error to stay on the step, and moves on.
func (w *ConfigWizard) selectStep(items []SelectItem, apply func(string) error, textPrompt string, textApply func(string) error) {
	display, keep, hasKeep := w.keepFor(w.step)
	if hasKeep {
		items = append([]SelectItem{{Value: wizardKeep, Label: "Keep current: " + display}}, items...)
	}
	w.selectList = newWizardSelectList(items, func(item SelectItem) {
		if item.Value == wizardKeep {
			keep()
			w.advance()
			return
		}
		if item.Value == wizardInput {
			w.openInput(textPrompt, textApply, true)
			return
		}
		if err := apply(item.Value); err != nil {
			w.errMsg = err.Error()
			return
		}
		w.advance()
	})
	w.selectList.onCancel = w.back
}

// openInput switches the current step to typed input.
func (w *ConfigWizard) openInput(prompt string, apply func(string) error, fromList bool) {
	w.selectList = nil
	w.textBuf = ""
	w.errMsg = ""
	w.prompt = prompt
	w.textApply = apply
	w.fromList = fromList
}

// unsetOr returns "" for wizardUnset, else v.
func unsetOr(v string) string {
	if v == wizardUnset {
		return ""
	}
	return v
}

// positiveInt parses a whole number greater than 0. Underscores are allowed.
func positiveInt(v string) (int, error) {
	n, err := strconv.Atoi(strings.ReplaceAll(v, "_", ""))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("enter a whole number greater than 0")
	}
	return n, nil
}

// effectiveMaxTokens is the max output tokens the saved model will use.
func (w *ConfigWizard) effectiveMaxTokens() int {
	if w.maxTokens > 0 {
		return w.maxTokens
	}
	return config.DefaultMaxTokens
}

// checkBudget checks a thinking budget with the rules of
// config.ResolveThinking.
func (w *ConfigWizard) checkBudget(n int) error {
	if n < config.MinThinkingBudget {
		return fmt.Errorf("the budget must be at least %d", config.MinThinkingBudget)
	}
	if max := w.effectiveMaxTokens(); n >= max {
		return fmt.Errorf("the budget must be below max output tokens (%d)", max)
	}
	return nil
}

// presetItems lists the theme presets, the default first.
func presetItems(def string) []SelectItem {
	names := make([]string, 0, len(style.Presets))
	for name := range style.Presets {
		if name != def {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	items := []SelectItem{{Value: wizardUnset, Label: def + " (default)", Description: hexColor(style.Presets[def])}}
	for _, n := range names {
		items = append(items, SelectItem{Value: n, Label: n, Description: hexColor(style.Presets[n])})
	}
	return items
}

// hexColor returns c as a lower-case #rrggbb code.
func hexColor(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// textOnly makes a typed-input step that stores v with set. When the step
// has a current value, it shows a list with "Keep current" and "Enter a new
// value" first.
func (w *ConfigWizard) textOnly(prompt string, set func(string) error) {
	if _, _, ok := w.keepFor(w.step); ok {
		w.prompt = prompt
		w.selectStep([]SelectItem{{Value: wizardInput, Label: "Enter a new value"}}, nil, prompt, set)
		return
	}
	w.openInput(prompt, set, false)
}

func (w *ConfigWizard) buildStep() {
	w.selectList = nil
	w.textBuf = ""
	w.textApply = nil
	w.fromList = false
	w.errMsg = ""
	w.group, w.title = stepTitle(w.step)

	switch w.step {
	case wizardStepWire:
		w.prompt = "Select wire format:"
		w.selectStep([]SelectItem{
			{Value: "anthropic", Label: "anthropic", Description: "Anthropic API format"},
			{Value: "openai", Label: "openai", Description: "OpenAI-compatible format"},
		}, func(v string) error { w.wire = v; return nil }, "", nil)

	case wizardStepBaseURL:
		w.textOnly("Enter base URL (e.g. https://api.anthropic.com):", func(v string) error { w.baseURL = v; return nil })

	case wizardStepKeySource:
		w.prompt = "How is your API key provided?"
		w.selectStep([]SelectItem{
			{Value: "env", Label: "Environment variable", Description: "read from an env var at runtime"},
			{Value: "literal", Label: "Literal value", Description: "store the key directly in config"},
			{Value: "none", Label: "No key", Description: "the server needs no key (local servers)"},
		}, func(v string) error { w.keySource, w.keyValue = v, ""; return nil }, "", nil)

	case wizardStepKeyValue:
		prompt := "Enter API key:"
		if w.keySource == "env" {
			prompt = "Enter environment variable name (e.g. ANTHROPIC_API_KEY):"
		}
		w.textOnly(prompt, func(v string) error { w.keyValue = v; return nil })

	case wizardStepModelName:
		w.textOnly("Enter model name (e.g. claude-sonnet-4-20250514):", func(v string) error { w.modelName = v; return nil })

	case wizardStepContextWindow:
		w.textOnly("Enter the model's context window in tokens (e.g. 128000):", func(v string) error {
			n, err := positiveInt(v)
			if err != nil {
				return fmt.Errorf("enter a whole number of tokens greater than 0")
			}
			w.ctxWindow = n
			return nil
		})

	case wizardStepMaxTokens:
		w.prompt = "Max output tokens per turn:"
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: fmt.Sprintf("Default (%d)", config.DefaultMaxTokens), Description: "leave maxTokens unset"},
			{Value: wizardInput, Label: "Enter a number"},
		}, func(string) error { w.maxTokens = 0; return nil },
			"Enter max output tokens (a whole number greater than 0):", func(v string) error {
				n, err := positiveInt(v)
				if err != nil {
					return err
				}
				w.maxTokens = n
				return nil
			})

	case wizardStepReasoningEffort:
		w.prompt = "Reasoning effort (sent as output_config.effort):"
		if w.wire == string(config.WireOpenAI) {
			w.prompt = "Reasoning effort (sent as reasoning_effort):"
		}
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: "Not set", Description: "use the server default"},
			{Value: "low", Label: "low"},
			{Value: "medium", Label: "medium"},
			{Value: "high", Label: "high"},
		}, func(v string) error { w.reasoningEffort = unsetOr(v); return nil }, "", nil)

	case wizardStepMaxTokensField:
		w.prompt = "Request field for the output limit:"
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: "max_tokens (default)", Description: "most OpenAI-compatible servers"},
			{Value: config.MaxTokensFieldMaxCompletionTokens, Label: config.MaxTokensFieldMaxCompletionTokens, Description: "newer OpenAI models"},
		}, func(v string) error { w.maxTokensField = unsetOr(v); return nil }, "", nil)

	case wizardStepThinking:
		w.prompt = "Thinking mode:"
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: "adaptive (default)", Description: "the model decides how much to think"},
			{Value: "budget", Label: "budget", Description: "a fixed thinking token budget"},
			{Value: "off", Label: "off", Description: "no thinking"},
		}, func(v string) error { w.thinking = unsetOr(v); return nil }, "", nil)

	case wizardStepThinkingBudget:
		w.prompt = "Thinking token budget:"
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: fmt.Sprintf("Default (%d)", config.DefaultThinkingBudget), Description: "leave thinkingBudget unset"},
			{Value: wizardInput, Label: "Enter a number"},
		}, func(string) error {
			if err := w.checkBudget(config.DefaultThinkingBudget); err != nil {
				return err
			}
			w.thinkingBudget = 0
			return nil
		}, fmt.Sprintf("Enter the thinking budget (at least %d, below max output tokens):", config.MinThinkingBudget), func(v string) error {
			n, err := positiveInt(v)
			if err != nil {
				return err
			}
			if err := w.checkBudget(n); err != nil {
				return err
			}
			w.thinkingBudget = n
			return nil
		})

	case wizardStepPromptCache:
		w.prompt = "Prompt caching:"
		w.selectStep([]SelectItem{
			{Value: "off", Label: "Off (default)"},
			{Value: "on", Label: "On", Description: "cache the system prompt and history between turns"},
		}, func(v string) error { w.promptCache = v == "on"; return nil }, "", nil)

	case wizardStepConfigName:
		w.textOnly("Enter config name (key in modelConfig map, e.g. claude):", func(v string) error { w.configName = v; return nil })

	case wizardStepSudoCache:
		w.prompt = "Cache sudo password in memory for the session?"
		w.selectStep([]SelectItem{
			{Value: "no", Label: "No", Description: "ask for the password on every sudo command"},
			{Value: "yes", Label: "Yes", Description: "ask once, reuse until gohome exits"},
		}, func(v string) error { w.sudoCache = v == "yes"; return nil }, "", nil)

	case wizardStepWebSearch:
		w.prompt = "Web search:"
		w.selectStep([]SelectItem{
			{Value: "off", Label: "Off (default)", Description: "no web_search or web_fetch tools"},
			{Value: "searxng", Label: "SearXNG", Description: "use your SearXNG instance"},
		}, func(v string) error { w.webSearch = v == "searxng"; return nil }, "", nil)

	case wizardStepWebSearchURL:
		w.textOnly("Enter the SearXNG base URL (e.g. http://localhost:8080):", func(v string) error {
			if err := (config.WebSearchConfig{Backend: "searxng", BaseURL: v}).Validate(); err != nil {
				return err
			}
			w.webSearchURL = v
			return nil
		})

	case wizardStepSystemPromptAppend:
		w.prompt = "Extra instructions added to the end of the system prompt:"
		w.selectStep([]SelectItem{
			{Value: wizardUnset, Label: "No extra instructions"},
			{Value: wizardInput, Label: "Add instructions", Description: "one line, saved as systemPrompt.append"},
		}, func(string) error { w.appendText = ""; return nil },
			"Enter the instructions (one line):", func(v string) error { w.appendText = v; return nil })

	case wizardStepThemeSelection:
		w.prompt = "Selection colour (selected entries and list rows):"
		w.selectStep(presetItems(style.DefaultSelection), func(v string) error { w.themeSelection = unsetOr(v); return nil }, "", nil)

	case wizardStepThemeInlineCode:
		w.prompt = "Inline code colour:"
		w.selectStep(presetItems(style.DefaultInlineCodeHighlights), func(v string) error { w.themeInlineCode = unsetOr(v); return nil }, "", nil)

	case wizardStepConfirm:
		w.rebuildConfirmStep()

	case wizardStepDenylistOffer:
		w.prompt = "Would you like to configure a shell command denylist?"
		w.selectList = newWizardSelectList([]SelectItem{
			{Value: "yes", Label: "Yes", Description: "add the default patterns to ~/.gohome/denylist.json"},
			{Value: "no", Label: "No", Description: "skip denylist setup"},
		}, func(item SelectItem) {
			if item.Value == "yes" {
				if err := w.scaffoldDenylist(); err != nil {
					w.errMsg = "Denylist setup failed: " + err.Error()
					return
				}
				w.step = wizardStepDenylistDone
				w.buildStep()
				return
			}
			w.onCancel()
		})
		w.selectList.onCancel = w.onCancel

	case wizardStepDenylistDone:
		w.prompt = "Wrote " + w.denylistPath()
		w.selectList = newWizardSelectList([]SelectItem{{Value: "close", Label: "Close"}}, func(SelectItem) {
			w.onCancel()
		})
		w.selectList.onCancel = w.onCancel
	}
}

// stepTitles holds the header group and title of each step.
var stepTitles = map[wizardStep][2]string{
	wizardStepWire:               {"Model", "wire format"},
	wizardStepBaseURL:            {"Model", "base URL"},
	wizardStepKeySource:          {"Model", "API key"},
	wizardStepKeyValue:           {"Model", "API key value"},
	wizardStepModelName:          {"Model", "model name"},
	wizardStepContextWindow:      {"Model", "context window"},
	wizardStepMaxTokens:          {"Model", "max output tokens"},
	wizardStepReasoningEffort:    {"Model", "reasoning effort"},
	wizardStepMaxTokensField:     {"Model", "output limit field"},
	wizardStepThinking:           {"Model", "thinking"},
	wizardStepThinkingBudget:     {"Model", "thinking budget"},
	wizardStepPromptCache:        {"Model", "prompt caching"},
	wizardStepConfigName:         {"Model", "config name"},
	wizardStepSudoCache:          {"Sudo", "password cache"},
	wizardStepWebSearch:          {"Web search", "backend"},
	wizardStepWebSearchURL:       {"Web search", "SearXNG URL"},
	wizardStepSystemPromptAppend: {"System prompt", "extra instructions"},
	wizardStepThemeSelection:     {"Theme", "selection colour"},
	wizardStepThemeInlineCode:    {"Theme", "inline code colour"},
	wizardStepConfirm:            {"Confirm", "summary"},
	wizardStepDenylistOffer:      {"Denylist", "shell commands"},
	wizardStepDenylistDone:       {"Denylist", "shell commands"},
}

// stepTitle returns the group and title shown in the header.
func stepTitle(s wizardStep) (group, title string) {
	t := stepTitles[s]
	return t[0], t[1]
}

func (w *ConfigWizard) rebuildConfirmStep() {
	w.prompt = w.summaryText()
	items := []SelectItem{
		{Value: "save", Label: "Save", Description: "write " + w.outputPath},
		{Value: "cancel", Label: "Cancel", Description: "discard and go back"},
	}
	w.selectList = newWizardSelectList(items, func(item SelectItem) {
		if item.Value == "save" {
			if err := w.save(); err != nil {
				w.errMsg = "Save failed: " + err.Error()
				return
			}
			w.step = wizardStepDenylistOffer
			w.buildStep()
		} else {
			w.onCancel()
		}
	})
	w.selectList.onCancel = w.back
}

// orDefault returns v, or "default" when v is empty.
func orDefault(v string) string {
	if v == "" {
		return "default"
	}
	return v
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (w *ConfigWizard) summaryText() string {
	var sb strings.Builder
	line := func(label, value string) { fmt.Fprintf(&sb, "  %-13s %s\n", label+":", value) }
	sb.WriteString("Setup summary:\n")
	line("Config name", w.configName)
	line("Wire format", w.wire)
	line("Base URL", w.baseURL)
	switch w.keySource {
	case "env":
		line("API key env", w.keyValue)
	case "none":
		line("API key", "none")
	default:
		line("API key", maskKey(w.keyValue))
	}
	line("Model name", w.modelName)
	line("Context", fmt.Sprintf("%d tokens", w.ctxWindow))
	maxTok := fmt.Sprintf("default (%d)", config.DefaultMaxTokens)
	if w.maxTokens > 0 {
		maxTok = strconv.Itoa(w.maxTokens)
	}
	line("Max output", maxTok)
	if w.wire == string(config.WireOpenAI) {
		line("Reasoning", orDefault(w.reasoningEffort))
		line("Limit field", orDefault(w.maxTokensField))
	} else {
		thinking := orDefault(w.thinking)
		if w.thinking == "budget" {
			budget := config.DefaultThinkingBudget
			if w.thinkingBudget > 0 {
				budget = w.thinkingBudget
			}
			thinking = fmt.Sprintf("budget (%d)", budget)
		}
		line("Thinking", thinking)
		line("Reasoning", orDefault(w.reasoningEffort))
		line("Prompt cache", onOff(w.promptCache))
	}
	line("Sudo cache", onOff(w.sudoCache))
	web := "off"
	if w.webSearch {
		web = "SearXNG at " + w.webSearchURL
	}
	line("Web search", web)
	extra := "none"
	if w.appendText != "" {
		extra = w.appendText
	}
	line("Extra prompt", extra)
	line("Selection", orDefault(w.themeSelection))
	line("Inline code", orDefault(w.themeInlineCode))
	return sb.String()
}

// maskKey hides a literal API key except its last 4 characters.
func maskKey(k string) string {
	r := []rune(k)
	if len(r) <= 4 {
		return "****"
	}
	return "****" + string(r[len(r)-4:])
}

func (w *ConfigWizard) denylistPath() string {
	return filepath.Join(filepath.Dir(w.outputPath), "denylist.json")
}

// scaffoldDenylist adds the built-in deny patterns to denylist.json. Patterns
// and other keys already in the file are kept.
func (w *ConfigWizard) scaffoldDenylist() error {
	path := w.denylistPath()
	obj, err := config.ReadObject(path)
	if err != nil {
		return err
	}
	var shell []string
	if raw, ok := obj["shell"]; ok {
		if err := json.Unmarshal(raw, &shell); err != nil {
			return fmt.Errorf("shell in %s is not a list of strings: %w", path, err)
		}
	}
	have := make(map[string]bool, len(shell))
	for _, p := range shell {
		have[p] = true
	}
	for _, p := range guard.DefaultDenyPatterns {
		if !have[p] {
			shell = append(shell, p)
		}
	}
	if obj["shell"], err = config.MarshalNoEscape(shell); err != nil {
		return err
	}
	return config.WriteObject(path, obj)
}

// Render returns the wizard UI as lines of text.
func (w *ConfigWizard) Render(width int) []string {
	var lines []string
	if confirm, i := w.stepIndex(wizardStepConfirm), w.stepIndex(w.step); i >= 0 && i <= confirm {
		lines = append(lines, WrapText(fmt.Sprintf("Setup Wizard (step %d/%d) · %s: %s", i+1, confirm+1, w.group, w.title), width)...)
	} else {
		lines = append(lines, WrapText("Setup Wizard · "+w.group, width)...)
	}
	if r := w.opts.Repair; r != nil {
		lines = append(lines, WrapText(fmt.Sprintf("Settings could not be loaded: %v", r.LoadErr), width)...)
		lines = append(lines, WrapText("Backup saved to "+r.BackupPath+". Valid settings will be kept.", width)...)
	}
	lines = append(lines, "")
	lines = append(lines, WrapText(w.prompt, width)...)
	if w.errMsg != "" {
		lines = append(lines, WrapText(w.errMsg, width)...)
	}

	if w.selectList != nil {
		lines = append(lines, w.selectList.Render(width)...)
	} else {
		lines = append(lines, "> "+w.textBuf+"\x1b[7m \x1b[0m")
		lines = append(lines, "Enter to continue, Esc to go back")
	}
	return lines
}

// HandleInput processes a key event for the current wizard step.
func (w *ConfigWizard) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if w.selectList != nil {
		return w.selectList.HandleInput(msg)
	}

	switch msg.String() {
	case "enter":
		val := strings.TrimSpace(w.textBuf)
		if val == "" || w.textApply == nil {
			return nil
		}
		if err := w.textApply(val); err != nil {
			w.errMsg = err.Error()
			return nil
		}
		w.advance()
	case "esc":
		if w.fromList {
			w.buildStep() // back to the step's list
			return nil
		}
		w.back()
	case "backspace":
		if len(w.textBuf) > 0 {
			_, size := utf8.DecodeLastRuneInString(w.textBuf)
			w.textBuf = w.textBuf[:len(w.textBuf)-size]
		}
	default:
		w.addText(typedText(msg))
	}
	return nil
}

// HandlePaste adds pasted text to the current step, as if it were typed.
func (w *ConfigWizard) HandlePaste(text string) {
	if w.selectList != nil {
		w.selectList.HandlePaste(text)
		return
	}
	w.addText(text)
}

// addText adds s to the typed-input buffer, without NUL runes.
func (w *ConfigWizard) addText(s string) {
	w.textBuf += strings.ReplaceAll(s, "\x00", "")
}

// newWizardSelectList builds a select list that wraps long descriptions.
func newWizardSelectList(items []SelectItem, onSelect func(SelectItem)) *SelectListComponent {
	sl := NewSelectList(items, onSelect)
	sl.WrapDescriptions = true
	return sl
}
