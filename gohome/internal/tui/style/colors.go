package style

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

var Presets = map[string]color.Color{
	"navy":  lipgloss.Color("#00005f"),
	"slate": lipgloss.Color("#303a4a"),
	"teal":  lipgloss.Color("#1f3a3a"),
	"plum":  lipgloss.Color("#3a2440"),
	"olive": lipgloss.Color("#33361f"),
	"gray":  lipgloss.Color("#262626"),
}

const (
	DefaultSelection            = "navy"
	DefaultInlineCodeHighlights = "gray"
)

func ParseColor(s string) (color.Color, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if c, ok := Presets[s]; ok {
		return c, nil
	}
	hex, ok := strings.CutPrefix(s, "#")
	if !ok || (len(hex) != 3 && len(hex) != 6) || strings.Trim(hex, "0123456789abcdef") != "" {
		return nil, fmt.Errorf("unknown colour %q", s)
	}
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	return lipgloss.Color("#" + hex), nil
}

func (t Timeline) WithColors(selection, inlineCodeHighlights string) (Timeline, []string) {
	var warns []string
	parse := func(key, val, def string) (color.Color, bool) {
		if strings.TrimSpace(val) == "" {
			return nil, false
		}
		c, err := ParseColor(val)
		if err != nil {
			warns = append(warns, fmt.Sprintf("theme.%s: unknown colour %q, using %s", key, val, def))
			return nil, false
		}
		return c, true
	}
	if c, ok := parse("selection", selection, DefaultSelection); ok {
		t.SelectionBand = t.SelectionBand.Background(c)
	}
	if c, ok := parse("inlineCodeHighlights", inlineCodeHighlights, DefaultInlineCodeHighlights); ok {
		t.InlineCode = t.InlineCode.Background(c)
	}
	return t, warns
}
