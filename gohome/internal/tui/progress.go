package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	charFilled = "▓"
	charEmpty  = "░"
)

func barCells(used, total, width int) int {
	if total <= 0 || width <= 0 {
		return 0
	}
	ratio := min(max(float64(used)/float64(total), 0), 1)
	return int(ratio * float64(width))
}

func progressBar(used, total, width int) string {
	if width <= 0 {
		return ""
	}

	filled := barCells(used, total, width)
	empty := width - filled

	ratio := 0.0
	if total > 0 {
		ratio = min(float64(used)/float64(total), 1)
	}

	var c color.Color
	switch {
	case ratio < 0.80:
		c = lipgloss.Color("2")
	case ratio <= 0.95:
		c = lipgloss.Color("3")
	default:
		c = lipgloss.Color("1")
	}

	bar := strings.Repeat(charFilled, filled) + strings.Repeat(charEmpty, empty)
	return lipgloss.NewStyle().Foreground(c).Render(bar)
}
