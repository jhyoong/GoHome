package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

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

const (
	wizardInput = "__input"
	wizardUnset = "__unset"
)

type WizardOptions struct {
	Path        string
	ProjectPath string
	Current     map[string]json.RawMessage
	Repair      *WizardRepair
}

type WizardRepair struct {
	LoadErr    error
	BackupPath string
}

type ConfigWizard struct {
	opts     WizardOptions
	step     wizardStep
	onCancel func()
	onSave   func(path string)

	wire            string
	baseURL         string
	keySource       string
	keyValue        string
	modelName       string
	ctxWindow       int
	maxTokens       int
	reasoningEffort string
	maxTokensField  string
	thinking        string
	thinkingBudget  int
	promptCache     bool
	configName      string
	sudoCache       bool
	webSearch       bool
	webSearchURL    string
	appendText      string
	themeSelection  string
	themeInlineCode string

	selectList *SelectListComponent
	input      lineInput
	textApply  func(string) error
	fromList   bool
	prompt     string
	errMsg     string
	maxH       int
	dropped    []string
}

func (w *ConfigWizard) SetMaxH(h int) { w.maxH = h }

func (w *ConfigWizard) Dropped() []string { return w.dropped }

func NewConfigWizard(opts WizardOptions, onCancel func(), onSave func(path string)) *ConfigWizard {
	w := &ConfigWizard{
		opts:     opts,
		onCancel: onCancel,
		onSave:   onSave,
		step:     wizardStepWire,
	}
	w.buildStep()
	return w
}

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

func (w *ConfigWizard) stepIndex(s wizardStep) int {
	return slices.Index(w.path(), s)
}

func (w *ConfigWizard) advance() {
	p := w.path()
	if i := w.stepIndex(w.step); i >= 0 && i+1 < len(p) {
		w.step = p[i+1]
	}
	w.buildStep()
}

func (w *ConfigWizard) back() {
	i := w.stepIndex(w.step)
	if i <= 0 {
		w.onCancel()
		return
	}
	w.step = w.path()[i-1]
	w.buildStep()
}

func (w *ConfigWizard) selectStep(prompt string, items []SelectItem, apply func(string) error, textPrompt string, textApply func(string) error) {
	w.prompt = prompt
	display, keep, hasKeep := w.keepFor(w.step)
	if hasKeep {
		items = append([]SelectItem{{Value: wizardKeep, Label: "Keep current: " + showLine(display)}}, items...)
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

func (w *ConfigWizard) openInput(prompt string, apply func(string) error, fromList bool) {
	w.selectList = nil
	w.input = lineInput{secret: w.step == wizardStepKeyValue && w.keySource != "env"}
	w.errMsg = ""
	w.prompt = prompt
	w.textApply = apply
	w.fromList = fromList
}

func unsetOr(v string) string {
	if v == wizardUnset {
		return ""
	}
	return v
}

func positiveInt(v string) (int, error) {
	n, err := strconv.Atoi(strings.ReplaceAll(v, "_", ""))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("enter a whole number greater than 0")
	}
	return n, nil
}

func (w *ConfigWizard) effectiveMaxTokens() int {
	if w.maxTokens > 0 {
		return w.maxTokens
	}
	return config.DefaultMaxTokens
}

func (w *ConfigWizard) checkBudget(n int) error {
	if n < config.MinThinkingBudget {
		return fmt.Errorf("the budget must be at least %d", config.MinThinkingBudget)
	}
	if max := w.effectiveMaxTokens(); n >= max {
		return fmt.Errorf("the budget must be below max output tokens (%d)", max)
	}
	return nil
}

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

func hexColor(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func (w *ConfigWizard) textOnly(prompt string, set func(string) error) {
	if _, _, ok := w.keepFor(w.step); ok {
		w.selectStep(prompt, []SelectItem{{Value: wizardInput, Label: "Enter a new value"}}, nil, prompt, set)
		return
	}
	w.openInput(prompt, set, false)
}

func (w *ConfigWizard) buildStep() {
	w.selectList = nil
	w.input = lineInput{}
	w.textApply = nil
	w.fromList = false
	w.errMsg = ""

	switch w.step {
	case wizardStepWire:
		w.selectStep("Select wire format:", []SelectItem{
			{Value: "anthropic", Label: "anthropic", Description: "Anthropic API format"},
			{Value: "openai", Label: "openai", Description: "OpenAI-compatible format"},
		}, func(v string) error { w.wire = v; return nil }, "", nil)

	case wizardStepBaseURL:
		w.textOnly("Enter base URL (e.g. https://api.anthropic.com):", func(v string) error {
			if err := config.ValidateBaseURL(v); err != nil {
				return err
			}
			if strings.ContainsFunc(v, unicode.IsSpace) {
				return fmt.Errorf("a URL cannot contain white space")
			}
			w.baseURL = v
			return nil
		})

	case wizardStepKeySource:
		w.selectStep("How is your API key provided?", []SelectItem{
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
		w.selectStep("Max output tokens per turn:", []SelectItem{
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
		field := "output_config.effort"
		if w.wire == string(config.WireOpenAI) {
			field = "reasoning_effort"
		}
		w.selectStep("Reasoning effort (sent as "+field+"):", []SelectItem{
			{Value: wizardUnset, Label: "Not set", Description: "use the server default"},
			{Value: "low", Label: "low"},
			{Value: "medium", Label: "medium"},
			{Value: "high", Label: "high"},
		}, func(v string) error { w.reasoningEffort = unsetOr(v); return nil }, "", nil)

	case wizardStepMaxTokensField:
		w.selectStep("Request field for the output limit:", []SelectItem{
			{Value: wizardUnset, Label: "max_tokens (default)", Description: "most OpenAI-compatible servers"},
			{Value: config.MaxTokensFieldMaxCompletionTokens, Label: config.MaxTokensFieldMaxCompletionTokens, Description: "newer OpenAI models"},
		}, func(v string) error { w.maxTokensField = unsetOr(v); return nil }, "", nil)

	case wizardStepThinking:
		w.selectStep("Thinking mode:", []SelectItem{
			{Value: wizardUnset, Label: "adaptive (default)", Description: "the model decides how much to think"},
			{Value: "budget", Label: "budget", Description: "a fixed thinking token budget"},
			{Value: "off", Label: "off", Description: "no thinking"},
		}, func(v string) error { w.thinking = unsetOr(v); return nil }, "", nil)

	case wizardStepThinkingBudget:
		w.selectStep("Thinking token budget:", []SelectItem{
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
		w.selectStep("Prompt caching:", []SelectItem{
			{Value: "off", Label: "Off (default)"},
			{Value: "on", Label: "On", Description: "cache the system prompt and history between turns"},
		}, func(v string) error { w.promptCache = v == "on"; return nil }, "", nil)

	case wizardStepConfigName:
		w.textOnly("Enter config name (key in modelConfig map, e.g. claude):", func(v string) error { w.configName = v; return nil })

	case wizardStepSudoCache:
		w.selectStep("Cache sudo password in memory for the session?", []SelectItem{
			{Value: "no", Label: "No", Description: "ask for the password on every sudo command"},
			{Value: "yes", Label: "Yes", Description: "ask once, reuse until gohome exits"},
		}, func(v string) error { w.sudoCache = v == "yes"; return nil }, "", nil)

	case wizardStepWebSearch:
		w.selectStep("Web search:", []SelectItem{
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
		w.selectStep("Extra instructions added to the end of the system prompt:", []SelectItem{
			{Value: wizardUnset, Label: "No extra instructions"},
			{Value: wizardInput, Label: "Add instructions", Description: "one line, saved as systemPrompt.append"},
		}, func(string) error { w.appendText = ""; return nil },
			"Enter the instructions (one line):", func(v string) error { w.appendText = v; return nil })

	case wizardStepThemeSelection:
		w.selectStep("Selection colour (selected entries and list rows):", presetItems(style.DefaultSelection), func(v string) error { w.themeSelection = unsetOr(v); return nil }, "", nil)

	case wizardStepThemeInlineCode:
		w.selectStep("Inline code colour:", presetItems(style.DefaultInlineCodeHighlights), func(v string) error { w.themeInlineCode = unsetOr(v); return nil }, "", nil)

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

func (w *ConfigWizard) rebuildConfirmStep() {
	w.prompt = w.summaryText()
	items := []SelectItem{
		{Value: "save", Label: "Save", Description: "write " + w.opts.Path},
		{Value: "cancel", Label: "Cancel", Description: "close the wizard without saving"},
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

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (w *ConfigWizard) summaryText() string {
	var sb strings.Builder
	line := func(label, value string) { fmt.Fprintf(&sb, "  %-13s %s\n", label+":", showLine(value)) }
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
		line("Reasoning", cmp.Or(w.reasoningEffort, "default"))
		line("Limit field", cmp.Or(w.maxTokensField, "default"))
	} else {
		thinking := cmp.Or(w.thinking, "default")
		if w.thinking == "budget" {
			budget := config.DefaultThinkingBudget
			if w.thinkingBudget > 0 {
				budget = w.thinkingBudget
			}
			thinking = fmt.Sprintf("budget (%d)", budget)
		}
		line("Thinking", thinking)
		line("Reasoning", cmp.Or(w.reasoningEffort, "default"))
		line("Prompt cache", onOff(w.promptCache))
	}
	line("Sudo cache", onOff(w.sudoCache))
	web := "off"
	if w.webSearch {
		web = "SearXNG at " + w.webSearchURL
	}
	line("Web search", web)
	line("Extra prompt", cmp.Or(w.appendText, "none"))
	line("Selection", cmp.Or(w.themeSelection, "default"))
	line("Inline code", cmp.Or(w.themeInlineCode, "default"))
	return sb.String()
}

func maskKey(k string) string {
	r := []rune(k)
	if len(r) < 12 {
		return "****"
	}
	return "****" + string(r[len(r)-4:])
}

func (w *ConfigWizard) denylistPath() string {
	return filepath.Join(filepath.Dir(w.opts.Path), "denylist.json")
}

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

func (w *ConfigWizard) Render(width int) []string {
	var title, banner, errs []string
	if confirm, i := w.stepIndex(wizardStepConfirm), w.stepIndex(w.step); i >= 0 && i <= confirm {
		t := stepTitles[w.step]
		title = WrapText(fmt.Sprintf("Setup Wizard (step %d/%d) · %s: %s", i+1, confirm+1, t[0], t[1]), width)
	} else {
		title = WrapText("Setup Wizard · "+stepTitles[w.step][0], width)
	}
	if r := w.opts.Repair; r != nil {
		banner = append(WrapText(fmt.Sprintf("Settings could not be loaded: %v", r.LoadErr), width),
			WrapText("Backup saved to "+r.BackupPath+". Valid settings will be kept.", width)...)
	}
	gap := []string{""}
	prompt := WrapText(w.prompt, width)
	if w.step == wizardStepConfirm {
		prompt = strings.Split(w.prompt, "\n")
		for i, l := range prompt {
			prompt[i] = ellipsize(l, width)
		}
	}
	if w.errMsg != "" {
		errs = WrapText(w.errMsg, width)
	}
	choices, minChoices := []string{"> " + w.input.view(width-2), "Enter to continue, Esc to go back"}, 1
	if w.selectList != nil {
		choices = w.selectList.Render(width)
		minChoices = min(len(choices), minWizardList)
	}
	if w.maxH <= 0 {
		return slices.Concat(title, banner, gap, prompt, errs, choices)
	}

	over := len(title) + len(banner) + len(gap) + len(prompt) + len(errs) + len(choices) - w.maxH
	shrink := func(lines *[]string, keep int, cut func([]string, int, int) []string) {
		if n := len(*lines); over > 0 && n > keep {
			keep = max(n-over, keep)
			over -= n - keep
			*lines = cut(*lines, keep, width)
		}
	}
	if w.step == wizardStepConfirm {
		minChoices = len(w.selectList.filtered)
		shrink(&prompt, 1, cutSummary)
	}
	shrink(&banner, 1, cutLines)
	shrink(&gap, 0, cutLines)
	fit := cutLines
	if w.selectList != nil {
		fit = func(_ []string, room, width int) []string { return w.selectList.renderIn(width, room) }
	}
	shrink(&choices, minChoices, fit)
	shrink(&prompt, 1, cutLines)
	shrink(&title, 0, cutLines)
	shrink(&banner, 0, cutLines)
	shrink(&prompt, 0, cutLines)
	shrink(&errs, 1, cutLines)
	shrink(&choices, 1, fit)
	return slices.Concat(title, banner, gap, prompt, errs, choices)
}

const minWizardList = 4

func cutSummary(lines []string, room, width int) []string {
	if room < 2 {
		return cutLines(lines, room, width)
	}
	return append(slices.Clone(lines[:room-1]), fmt.Sprintf("  … %d more lines", len(lines)-room+1))
}

func (w *ConfigWizard) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if w.selectList != nil {
		return w.selectList.HandleInput(msg)
	}

	switch msg.String() {
	case "enter":
		val := strings.TrimSpace(w.input.buf)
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
			w.buildStep()
			return nil
		}
		w.back()
	case "backspace":
		w.input.backspace()
	default:
		w.input.add(typedText(msg))
	}
	return nil
}

func (w *ConfigWizard) HandlePaste(text string) {
	if w.selectList != nil {
		w.selectList.HandlePaste(text)
		return
	}
	w.input.add(text)
}

func newWizardSelectList(items []SelectItem, onSelect func(SelectItem)) *SelectListComponent {
	sl := NewSelectList(items, onSelect)
	sl.WrapDescriptions = true
	return sl
}
