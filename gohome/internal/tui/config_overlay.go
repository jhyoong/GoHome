package tui

import (
	"cmp"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// ConfigOverlay displays the merged configuration and provides
// action items (edit global, edit project, run wizard).
type ConfigOverlay struct {
	ann     config.AnnotatedSettings
	actions *SelectListComponent
	// cmd is the command the chosen action returned. HandleInput hands it on
	// once and clears it.
	cmd  tea.Cmd
	maxH int
	// scroll is the first visible line when the content is taller than maxH.
	scroll int
	// maxScroll is the largest valid scroll, computed by the last Render.
	maxScroll int
	// followSel asks the next Render to scroll the selected action into view.
	followSel bool
}

// NewConfigOverlay creates a ConfigOverlay with the given annotated settings.
// onClose is called when the user presses Esc.
// onEdit is called with the selected action value ("global", "project", or
// "wizard"). The command it returns is passed on by HandleInput.
func NewConfigOverlay(ann config.AnnotatedSettings, onClose func(), onEdit func(scope string) tea.Cmd) *ConfigOverlay {
	items := []SelectItem{
		{Value: "global", Label: "Edit global config", Description: ann.GlobalPath},
		{Value: "project", Label: "Edit project config", Description: ann.ProjectPath},
		{Value: "wizard", Label: "Run setup wizard", Description: "guided first-time setup"},
	}
	co := &ConfigOverlay{ann: ann}
	sl := NewSelectList(items, func(item SelectItem) {
		if onEdit != nil {
			co.cmd = onEdit(item.Value)
		}
	})
	sl.onCancel = onClose
	co.actions = sl
	return co
}

// HandlePaste adds pasted text to the filter, as if it were typed.
func (co *ConfigOverlay) HandlePaste(text string) {
	co.followSel = true
	co.actions.HandlePaste(text)
}

// SetMaxH sets the maximum height for scrollable content.
func (co *ConfigOverlay) SetMaxH(h int) { co.maxH = h }

// Render returns the terminal lines for the config overlay.
func (co *ConfigOverlay) Render(width int) []string {
	var sb strings.Builder

	sb.WriteString("Configuration\n")
	sb.WriteString(strings.Repeat("-", min(width, 40)) + "\n")

	sb.WriteString("\nModel Configs:\n")
	if len(co.ann.ModelConfig) == 0 {
		sb.WriteString("  (none)\n")
	} else {
		names := make([]string, 0, len(co.ann.ModelConfig))
		for k := range co.ann.ModelConfig {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			mc := co.ann.ModelConfig[name]
			src := cmp.Or(co.ann.ModelSources[name], config.SourceDefault)
			fmt.Fprintf(&sb, "  %s [%s]\n", name, src)
			fmt.Fprintf(&sb, "    wire: %s  model: %s\n", mc.Wire, mc.ModelName)
			if mc.BaseURL != "" {
				fmt.Fprintf(&sb, "    baseURL: %s\n", mc.BaseURL)
			}
			if mc.APIKey == "" && mc.APIKeyEnv == "" {
				sb.WriteString("    apiKey: none (no auth header)\n")
			}
			if mc.ChatTemplateEnableThinking {
				sb.WriteString("    chatTemplateEnableThinking: on\n")
			}
			if mc.Retry != nil {
				fmt.Fprintf(&sb, "    retry: %s\n", retrySummary(config.EffectiveRetry(co.ann.Retry, mc.Retry)))
			}
			if mc.HeaderTimeoutMs > 0 || mc.IdleTimeoutMs > 0 {
				fmt.Fprintf(&sb, "    timeouts: header %dms, idle %dms\n",
					timeoutMs(mc.HeaderTimeoutMs, common.DefaultResponseHeaderTimeout),
					timeoutMs(mc.IdleTimeoutMs, common.DefaultIdleTimeout))
			}
		}
	}

	sb.WriteString("\nSettings:\n")
	writeField := func(name string, value any) {
		src := cmp.Or(co.ann.Sources[name], config.SourceDefault)
		fmt.Fprintf(&sb, "  %-20s %-12v [%s]\n", name, value, src)
	}

	writeField("defaultModel", co.ann.DefaultModel)
	writeField("shellTimeoutMs", co.ann.ShellTimeoutMs)
	writeField("maxShellTimeoutMs", co.ann.MaxShellTimeoutMs)
	writeField("shellAllowCdOutsideProject", co.ann.ShellAllowCdOutsideProject)
	writeField("contextWarnPct", co.ann.ContextWarnPct)
	writeField("contextCritPct", co.ann.ContextCritPct)
	writeField("renderThrottleMs", co.ann.RenderThrottleMs)

	writeField("systemPrompt", systemPromptSummary(co.ann.SystemPrompt))

	writeField("retry", retrySummary(config.EffectiveRetry(co.ann.Retry, nil)))
	src := cmp.Or(co.ann.Sources["autoMode"], config.SourceDefault)
	fmt.Fprintf(&sb, "  %-20s %-12v [%s]\n", "maxClassifierRetries", co.ann.MaxClassifierRetries(), src)
	fmt.Fprintf(&sb, "  %-20s %-12v [%s]\n", "autoMode.maxTokens", co.ann.ClassifierMaxTokens(), src)
	fmt.Fprintf(&sb, "  %-20s %-12v [%s]\n", "autoMode.timeoutMs", co.ann.ClassifierTimeout().Milliseconds(), src)

	sb.WriteString("\nActions:\n")

	lines := append([]string{sb.String()}, co.actions.Render(width)...)

	if co.maxH <= 0 {
		return lines
	}
	return co.clip(strings.Split(strings.Join(lines, "\n"), "\n"))
}

// clip returns the visible window of lines plus a footer hint when the
// content is taller than maxH. Content that fits is returned unchanged.
func (co *ConfigOverlay) clip(lines []string) []string {
	if len(lines) <= co.maxH {
		co.scroll, co.maxScroll = 0, 0
		return lines
	}

	// Reserve one line for the footer.
	viewH := max(co.maxH-1, 1)

	if co.followSel {
		co.followSel = false
		for i, l := range lines {
			if strings.HasPrefix(StripAnsi(l), selMarker+"  ") {
				if i < co.scroll {
					co.scroll = i
				} else if i >= co.scroll+viewH {
					co.scroll = i - viewH + 1
				}
				break
			}
		}
	}

	co.maxScroll = len(lines) - viewH
	co.scroll = min(max(co.scroll, 0), co.maxScroll)

	visible := append([]string(nil), lines[co.scroll:co.scroll+viewH]...)
	if co.scroll >= co.maxScroll {
		visible = append(visible, "PgUp/PgDn to scroll · --END--")
	} else {
		visible = append(visible, "PgUp/PgDn to scroll · more below")
	}
	return visible
}

// HandleInput scrolls on PgUp/PgDn and delegates other keys to the embedded
// select list. Other keys can move the selection and keep it in view.
func (co *ConfigOverlay) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	step := max(co.maxH-2, 1)
	switch msg.String() {
	case "pgup":
		co.scroll = max(co.scroll-step, 0)
		return nil
	case "pgdown":
		co.scroll = min(co.scroll+step, co.maxScroll)
		return nil
	}
	// Every other key can change the selection: arrows, and typing in the filter.
	co.followSel = true
	co.actions.HandleInput(msg)
	cmd := co.cmd
	co.cmd = nil
	return cmd
}

// openConfigOverlayWith creates and displays a ConfigOverlay. Picking an
// action closes it, then opens the editor or the setup wizard.
func (m *Model) openConfigOverlayWith(ann config.AnnotatedSettings) {
	co := NewConfigOverlay(ann, func() { m.activeModal = nil }, func(scope string) tea.Cmd {
		m.activeModal = nil
		switch scope {
		case "global":
			return openConfigEditor(ann.GlobalPath)
		case "project":
			return openConfigEditor(ann.ProjectPath)
		case "wizard":
			current, _ := config.ReadObject(ann.GlobalPath)
			m.activeModal = NewConfigWizard(WizardOptions{
				Path:        ann.GlobalPath,
				ProjectPath: ann.ProjectPath,
				Current:     current,
			},
				func() { m.activeModal = nil },
				func(path string) {
					// Modal stays open for the denylist offer.
					m.statusMsg = "Config saved. Restart gohome to apply changes."
				},
			)
		}
		return nil
	})
	co.SetMaxH(m.approvalMaxHeight())
	m.activeModal = co
}

// timeoutMs returns ms, or def in milliseconds when ms is 0 or less.
func timeoutMs(ms int, def time.Duration) int64 {
	if ms > 0 {
		return int64(ms)
	}
	return def.Milliseconds()
}

// retrySummary formats effective retry settings on one line, for example
// "exponential, 3 retries, 250ms-30000ms".
func retrySummary(r config.RetryConfig) string {
	n := "no limit"
	if r.MaxRetries != nil && *r.MaxRetries >= 0 {
		n = fmt.Sprintf("%d retries", *r.MaxRetries)
	}
	if r.Mode == config.RetryModeFixed {
		return fmt.Sprintf("fixed, %s, %dms", n, r.BaseMs)
	}
	return fmt.Sprintf("%s, %s, %dms-%dms", r.Mode, n, r.BaseMs, r.MaxDelayMs)
}

// systemPromptSummary lists the system prompt sections that the settings
// change, in prompt order, or "(defaults)" when none are changed.
func systemPromptSummary(c *config.SystemPromptConfig) string {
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
