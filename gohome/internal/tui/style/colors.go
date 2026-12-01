package style

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Presets are the named colours accepted by the theme settings. They are
// dark shades, meant as backgrounds on a dark terminal.
var Presets = map[string]lipgloss.Color{
	"navy":  "#00005f",
	"slate": "#303a4a",
	"teal":  "#1f3a3a",
	"plum":  "#3a2440",
	"olive": "#33361f",
	"gray":  "#262626",
}

// Default preset names for the theme settings.
const (
	DefaultSelection            = "navy"
	DefaultInlineCodeHighlights = "gray"
)

// ParseColor turns a preset name (case-insensitive) or a hex code (#rgb or
// #rrggbb) into a colour. Hex codes are returned as lower-case #rrggbb.
func ParseColor(s string) (lipgloss.Color, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if c, ok := Presets[s]; ok {
		return c, nil
	}
	hex, ok := strings.CutPrefix(s, "#")
	if !ok || (len(hex) != 3 && len(hex) != 6) || strings.Trim(hex, "0123456789abcdef") != "" {
		return "", fmt.Errorf("unknown colour %q", s)
	}
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	return lipgloss.Color("#" + hex), nil
}

// WithColors returns a copy of t with the selection band and the inline code
// chip backgrounds set from the theme settings. An empty value keeps the
// default. An invalid value keeps the default and adds a warning.
func (t Timeline) WithColors(selection, inlineCodeHighlights string) (Timeline, []string) {
	var warns []string
	parse := func(key, val, def string) (lipgloss.Color, bool) {
		if strings.TrimSpace(val) == "" {
			return "", false
		}
		c, err := ParseColor(val)
		if err != nil {
			warns = append(warns, fmt.Sprintf("theme.%s: unknown colour %q, using %s", key, val, def))
			return "", false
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
