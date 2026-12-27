package tui

import (
	"cmp"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
)

type TokensOverlay struct {
	sv            *SessionView
	modelName     string
	contextWindow int
	maxH          int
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

func (o *TokensOverlay) SetMaxH(h int) { o.maxH = h }

func (o *TokensOverlay) Render(width int) []string {
	u := o.sv.Usage
	used := u.Total()
	total := o.contextWindow
	modelName := showLine(cmp.Or(o.modelName, "?"))
	lines := []string{
		fmt.Sprintf("Token usage -- %s -- %s", o.sv.ID, modelName),
		fmt.Sprintf("  Input tokens    %d", u.InputTokens),
		fmt.Sprintf("  Output tokens   %d", u.OutputTokens),
		fmt.Sprintf("  Cache reads     %d", u.CacheReadTokens),
		fmt.Sprintf("  Cache writes    %d", u.CacheWriteTokens),
		"  --------------------",
		fmt.Sprintf("  Total           %d / %d (%d%%)", used, total, usedPct(used, total)),
		"  Esc to close",
	}
	const totalRow = 6
	if over := len(lines) - o.maxH; o.maxH > 0 && over > 0 {
		lines = slices.Delete(lines, max(totalRow-over, 0), totalRow)
		lines = lines[:min(len(lines), o.maxH)]
	}
	return lines
}

func (o *TokensOverlay) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "esc" {
		o.onClose()
	}
	return nil
}
