package style

import (
	"testing"

	"charm.land/lipgloss/v2"
)

func TestDefaultTimeline_DistinctBands(t *testing.T) {
	tl := DefaultTimeline()
	bgs := map[string]any{
		"UserBand":      tl.UserBand.GetBackground(),
		"SelectionBand": tl.SelectionBand.GetBackground(),
		"DiffAdd":       tl.DiffAdd.GetBackground(),
		"DiffDel":       tl.DiffDel.GetBackground(),
	}
	seen := map[any]string{}
	for name, bg := range bgs {
		if bg == nil {
			t.Errorf("%s has no background", name)
			continue
		}
		if other, ok := seen[bg]; ok {
			t.Errorf("%s and %s share background %v", name, other, bg)
		}
		seen[bg] = name
	}
}

func TestParseColor_Presets(t *testing.T) {
	cases := map[string]string{
		"navy": "#00005f", "Slate": "#303a4a", "TEAL": "#1f3a3a",
		"plum": "#3a2440", "olive": "#33361f", " gray ": "#262626",
	}
	for in, want := range cases {
		got, err := ParseColor(in)
		if err != nil || got != lipgloss.Color(want) {
			t.Errorf("ParseColor(%q) = %v, %v; want %q", in, got, err, want)
		}
	}
}

func TestParseColor_Hex(t *testing.T) {
	cases := map[string]string{"#2a3550": "#2a3550", "#ABC": "#aabbcc", "#AbCdEf": "#abcdef"}
	for in, want := range cases {
		got, err := ParseColor(in)
		if err != nil || got != lipgloss.Color(want) {
			t.Errorf("ParseColor(%q) = %v, %v; want %q", in, got, err, want)
		}
	}
}

func TestParseColor_Invalid(t *testing.T) {
	for _, in := range []string{"", "pinkish", "#12", "#gggggg", "2a3550", "#1234567"} {
		if _, err := ParseColor(in); err == nil {
			t.Errorf("ParseColor(%q) succeeded, want error", in)
		}
	}
}

func TestWithColors_SetsBackgrounds(t *testing.T) {
	tl, warns := DefaultTimeline().WithColors("plum", "#112233")
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if bg := tl.SelectionBand.GetBackground(); bg != lipgloss.Color("#3a2440") {
		t.Errorf("SelectionBand bg = %v", bg)
	}
	if bg := tl.InlineCode.GetBackground(); bg != lipgloss.Color("#112233") {
		t.Errorf("InlineCode bg = %v", bg)
	}
	if fg := tl.InlineCode.GetForeground(); fg != DefaultTimeline().InlineCode.GetForeground() {
		t.Errorf("InlineCode text color changed to %v", fg)
	}
}

func TestWithColors_EmptyKeepsDefaults(t *testing.T) {
	def := DefaultTimeline()
	tl, warns := def.WithColors("", "")
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if tl.SelectionBand.GetBackground() != def.SelectionBand.GetBackground() ||
		tl.InlineCode.GetBackground() != def.InlineCode.GetBackground() {
		t.Error("empty values changed the defaults")
	}
}

func TestWithColors_InvalidWarnsAndKeepsDefault(t *testing.T) {
	def := DefaultTimeline()
	tl, warns := def.WithColors("pinkish", "#zz")
	if len(warns) != 2 {
		t.Fatalf("want 2 warnings, got %v", warns)
	}
	if warns[0] != `theme.selection: unknown colour "pinkish", using navy` {
		t.Errorf("warning = %q", warns[0])
	}
	if warns[1] != `theme.inlineCodeHighlights: unknown colour "#zz", using gray` {
		t.Errorf("warning = %q", warns[1])
	}
	if tl.SelectionBand.GetBackground() != def.SelectionBand.GetBackground() {
		t.Error("invalid selection changed the band")
	}
}
