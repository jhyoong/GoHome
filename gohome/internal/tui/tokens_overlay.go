package tui

import (
	"cmp"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type TokensOverlay struct {
	sv            *SessionView
	modelName     string
	contextWindow int
	onClose       func()
}

func NewTokensOverlay(sv *SessionView, modelName string, contextWindow int, onClose func()) *TokensOverlay {
	return &TokensOverlay{
		sv:            sv,
		modelName:     modelName,
		contextWindow: contextWindow,
		onClose:       onClose,
	}
}

func (o *TokensOverlay) Render(width int) []string {
	u := o.sv.Usage
	used := u.Total()
	total := o.contextWindow
	pct := 0
	if total > 0 {
		pct = min(int(float64(used)/float64(total)*100), 100)
	}
	modelName := showLine(cmp.Or(o.modelName, "?"))
	var sb strings.Builder
	fmt.Fprintf(&sb, "Token usage -- %s -- %s\n", o.sv.ID, modelName)
	fmt.Fprintf(&sb, "  Input tokens    %d\n", u.InputTokens)
	fmt.Fprintf(&sb, "  Output tokens   %d\n", u.OutputTokens)
	fmt.Fprintf(&sb, "  Cache reads     %d\n", u.CacheReadTokens)
	fmt.Fprintf(&sb, "  Cache writes    %d\n", u.CacheWriteTokens)
	sb.WriteString("  --------------------\n")
	fmt.Fprintf(&sb, "  Total           %d / %d (%d%%)\n", used, total, pct)
	sb.WriteString("  Esc to close")
	return []string{sb.String()}
}

func (o *TokensOverlay) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "esc" {
		o.onClose()
	}
	return nil
}
