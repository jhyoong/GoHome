package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

type wizardStep int

const (
	wizardStepWire wizardStep = iota
	wizardStepBaseURL
	wizardStepKeySource
	wizardStepKeyValue
	wizardStepModelName
	wizardStepContextWindow
	wizardStepConfigName
	wizardStepSudoCache
	wizardStepConfirm
	wizardStepDenylistOffer
	wizardStepDenylistDone
)

// ConfigWizard walks the user through creating a new model configuration.
type ConfigWizard struct {
	step       wizardStep
	onCancel   func()
	onSave     func(path string)
	outputPath string

	wire       string
	baseURL    string
	keySource  string // "env", "literal" or "none"
	keyValue   string
	modelName  string
	ctxWindow  int
	configName string
	sudoCache  bool

	selectList *SelectListComponent
	textBuf    string
	prompt     string
	errMsg     string // shown under the prompt when a write fails
}

// NewConfigWizard creates a wizard starting at the wire-format selection step.
func NewConfigWizard(onCancel func(), onSave func(path string)) *ConfigWizard {
	w := &ConfigWizard{
		onCancel: onCancel,
		onSave:   onSave,
	}
	home, err := os.UserHomeDir()
	if err == nil {
		w.outputPath = filepath.Join(home, ".gohome", "settings.json")
	}
	w.buildStep()
	return w
}

func (w *ConfigWizard) buildStep() {
	w.selectList = nil
	w.textBuf = ""
	w.errMsg = ""

	switch w.step {
	case wizardStepWire:
		w.prompt = "Select wire format:"
		items := []SelectItem{
			{Value: "anthropic", Label: "anthropic", Description: "Anthropic API format"},
			{Value: "openai", Label: "openai", Description: "OpenAI-compatible format"},
		}
		w.selectList = newWizardSelectList(items, func(item SelectItem) {
			w.wire = item.Value
			w.step++
			w.buildStep()
		})
		w.selectList.onCancel = w.onCancel

	case wizardStepBaseURL:
		w.prompt = "Enter base URL (e.g. https://api.anthropic.com):"

	case wizardStepKeySource:
		w.prompt = "How is your API key provided?"
		items := []SelectItem{
			{Value: "env", Label: "Environment variable", Description: "read from an env var at runtime"},
			{Value: "literal", Label: "Literal value", Description: "store the key directly in config"},
			{Value: "none", Label: "No key", Description: "the server needs no key (local servers)"},
		}
		w.selectList = newWizardSelectList(items, func(item SelectItem) {
			w.keySource = item.Value
			w.keyValue = ""
			w.step++
			if w.keySource == "none" {
				w.step = wizardStepModelName
			}
			w.buildStep()
		})
		w.selectList.onCancel = func() {
			w.step--
			w.buildStep()
		}

	case wizardStepKeyValue:
		if w.keySource == "env" {
			w.prompt = "Enter environment variable name (e.g. ANTHROPIC_API_KEY):"
		} else {
			w.prompt = "Enter API key:"
		}

	case wizardStepModelName:
		w.prompt = "Enter model name (e.g. claude-sonnet-4-20250514):"

	case wizardStepContextWindow:
		w.prompt = "Enter the model's context window in tokens (e.g. 128000):"

	case wizardStepConfigName:
		w.prompt = "Enter config name (key in modelConfig map, e.g. claude):"

	case wizardStepSudoCache:
		w.prompt = "Cache sudo password in memory for the session?"
		items := []SelectItem{
			{Value: "no", Label: "No", Description: "ask for the password on every sudo command"},
			{Value: "yes", Label: "Yes", Description: "ask once, reuse until gohome exits"},
		}
		w.selectList = newWizardSelectList(items, func(item SelectItem) {
			w.sudoCache = item.Value == "yes"
			w.step++
			w.buildStep()
		})
		w.selectList.onCancel = func() {
			w.step--
			w.buildStep()
		}

	case wizardStepConfirm:
		w.rebuildConfirmStep()

	case wizardStepDenylistOffer:
		w.prompt = "Would you like to configure a shell command denylist?"
		items := []SelectItem{
			{Value: "yes", Label: "Yes", Description: "add the default patterns to ~/.gohome/denylist.json"},
			{Value: "no", Label: "No", Description: "skip denylist setup"},
		}
		w.selectList = newWizardSelectList(items, func(item SelectItem) {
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
	w.selectList.onCancel = func() {
		w.step--
		w.buildStep()
	}
}

func (w *ConfigWizard) summaryText() string {
	var sb strings.Builder
	sb.WriteString("Setup summary:\n")
	fmt.Fprintf(&sb, "  Config name:  %s\n", w.configName)
	fmt.Fprintf(&sb, "  Wire format:  %s\n", w.wire)
	fmt.Fprintf(&sb, "  Base URL:     %s\n", w.baseURL)
	switch w.keySource {
	case "env":
		fmt.Fprintf(&sb, "  API key env:  %s\n", w.keyValue)
	case "none":
		sb.WriteString("  API key:      none\n")
	default:
		fmt.Fprintf(&sb, "  API key:      %s\n", w.keyValue)
	}
	fmt.Fprintf(&sb, "  Model name:   %s\n", w.modelName)
	fmt.Fprintf(&sb, "  Context:      %d tokens\n", w.ctxWindow)
	sudo := "off"
	if w.sudoCache {
		sudo = "on"
	}
	fmt.Fprintf(&sb, "  Sudo cache:   %s\n", sudo)
	return sb.String()
}

func (w *ConfigWizard) save() error {
	mc := config.ModelConfig{
		Wire:          config.Wire(w.wire),
		BaseURL:       w.baseURL,
		ModelName:     w.modelName,
		ContextWindow: w.ctxWindow,
	}
	switch w.keySource {
	case "env":
		mc.APIKeyEnv = w.keyValue
	case "literal":
		mc.APIKey = w.keyValue
	}

	// Merge into the existing file: keep every other key and model config.
	obj, err := readJSONObject(w.outputPath)
	if err != nil {
		return err
	}
	models := map[string]json.RawMessage{}
	if raw, ok := obj["modelConfig"]; ok {
		if err := json.Unmarshal(raw, &models); err != nil {
			return fmt.Errorf("modelConfig in %s is not an object: %w", w.outputPath, err)
		}
	}
	if models[w.configName], err = json.Marshal(mc); err != nil {
		return err
	}
	if obj["modelConfig"], err = json.Marshal(models); err != nil {
		return err
	}
	if obj["defaultModel"], err = json.Marshal(w.configName); err != nil {
		return err
	}
	if obj["cacheSudoPassword"], err = json.Marshal(w.sudoCache); err != nil {
		return err
	}

	if err := writeJSONObject(w.outputPath, obj); err != nil {
		return err
	}
	if w.onSave != nil {
		w.onSave(w.outputPath)
	}
	return nil
}

func (w *ConfigWizard) denylistPath() string {
	return filepath.Join(filepath.Dir(w.outputPath), "denylist.json")
}

// scaffoldDenylist adds the built-in deny patterns to denylist.json. Patterns
// and other keys already in the file are kept.
func (w *ConfigWizard) scaffoldDenylist() error {
	path := w.denylistPath()
	obj, err := readJSONObject(path)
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
	if obj["shell"], err = marshalNoEscape(shell); err != nil {
		return err
	}
	return writeJSONObject(path, obj)
}

// readJSONObject reads the JSON object in the file at path. A missing file
// gives an empty object. A file that is not a JSON object is an error, so the
// caller does not overwrite it.
func readJSONObject(path string) (map[string]json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return obj, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return obj, nil
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("%s is not a valid JSON object, not changed: %w", path, err)
	}
	if obj == nil { // the file held "null"
		obj = map[string]json.RawMessage{}
	}
	return obj, nil
}

// writeJSONObject writes obj to path as indented JSON. New files and folders
// are owner-only, since the file may hold a literal API key. Existing ones
// keep their mode.
func writeJSONObject(path string, obj map[string]json.RawMessage) error {
	data, err := marshalNoEscape(obj)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// marshalNoEscape encodes v as indented JSON without HTML escaping, so "&"
// stays readable in the file.
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Render returns the wizard UI as lines of text.
func (w *ConfigWizard) Render(width int) []string {
	var lines []string
	stepNum := int(w.step) + 1
	lines = append(lines, fmt.Sprintf("Setup Wizard (step %d/11)", stepNum))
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
func (w *ConfigWizard) HandleInput(msg tea.KeyMsg) tea.Cmd {
	if w.selectList != nil {
		return w.selectList.HandleInput(msg)
	}

	switch msg.Type {
	case tea.KeyEnter:
		val := strings.TrimSpace(w.textBuf)
		if val == "" {
			return nil
		}
		switch w.step {
		case wizardStepBaseURL:
			w.baseURL = val
		case wizardStepKeyValue:
			w.keyValue = val
		case wizardStepModelName:
			w.modelName = val
		case wizardStepContextWindow:
			n, err := strconv.Atoi(strings.ReplaceAll(val, "_", ""))
			if err != nil || n <= 0 {
				w.errMsg = "Enter a whole number of tokens greater than 0."
				return nil
			}
			w.ctxWindow = n
		case wizardStepConfigName:
			w.configName = val
		}
		w.step++
		w.buildStep()
	case tea.KeyEsc:
		switch {
		case w.step == wizardStepWire:
			w.onCancel()
		case w.step == wizardStepModelName && w.keySource == "none":
			w.step = wizardStepKeySource
			w.buildStep()
		default:
			w.step--
			w.buildStep()
		}
	case tea.KeyBackspace:
		if len(w.textBuf) > 0 {
			_, size := utf8.DecodeLastRuneInString(w.textBuf)
			w.textBuf = w.textBuf[:len(w.textBuf)-size]
		}
	case tea.KeyRunes:
		for _, r := range msg.Runes {
			if r != 0 {
				w.textBuf += string(r)
			}
		}
	}
	return nil
}

// newWizardSelectList builds a select list that wraps long descriptions.
func newWizardSelectList(items []SelectItem, onSelect func(SelectItem)) *SelectListComponent {
	sl := NewSelectList(items, onSelect)
	sl.WrapDescriptions = true
	return sl
}
