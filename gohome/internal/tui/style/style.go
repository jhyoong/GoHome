package style

import "github.com/charmbracelet/lipgloss"

// Theme holds the status bar and notification styles. The timeline styles
// are a Timeline, built by DefaultTimeline.
type Theme struct {
	StatusBar    lipgloss.Style
	Notification lipgloss.Style
}

// Timeline holds the styles for the main chat timeline. Colors are
// 256-color values and assume a dark terminal background.
type Timeline struct {
	UserBand, SelectionBand              lipgloss.Style // background only
	UserMarker, SelectionMarker          lipgloss.Style
	AssistantMarker, OKMarker, ErrMarker lipgloss.Style
	PendingMarker, SubagentMarker        lipgloss.Style
	ThinkingMarker, Thinking             lipgloss.Style
	UserText, ToolName, ToolArg          lipgloss.Style
	Gutter, Hint, ErrText, PendingText   lipgloss.Style
	DiffAdd, DiffDel, DiffLineNo         lipgloss.Style // DiffAdd/DiffDel set background and foreground
	Notice, Stats, Shadow                lipgloss.Style
	InlineCode                           lipgloss.Style // `code` spans in markdown
}

// Default returns a Theme with sensible terminal-aware defaults.
func Default() Theme {
	return Theme{
		StatusBar: lipgloss.NewStyle().
			Foreground(lipgloss.Color("8")).
			Background(lipgloss.Color("0")),
		Notification: lipgloss.NewStyle().
			Foreground(lipgloss.Color("11")),
	}
}

// DefaultTimeline returns the default timeline styles.
func DefaultTimeline() Timeline {
	fg := func(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }
	bg := func(c string) lipgloss.Style { return lipgloss.NewStyle().Background(lipgloss.Color(c)) }
	return Timeline{
		UserBand:        bg("236"),
		SelectionBand:   bg("17"), // dark navy, so it is clearly not the gray user band
		UserMarker:      fg("75").Bold(true),
		SelectionMarker: fg("75").Bold(true),
		AssistantMarker: fg("255"),
		OKMarker:        fg("114"),
		ErrMarker:       fg("203"),
		PendingMarker:   fg("179"),
		SubagentMarker:  fg("177"),
		ThinkingMarker:  fg("240"),
		Thinking:        fg("245").Italic(true),
		UserText:        fg("255"),
		ToolName:        lipgloss.NewStyle().Bold(true),
		ToolArg:         fg("244"),
		Gutter:          fg("240"),
		Hint:            fg("244"),
		ErrText:         fg("203"),
		PendingText:     fg("179"),
		DiffAdd:         bg("22").Foreground(lipgloss.Color("151")),
		DiffDel:         bg("52").Foreground(lipgloss.Color("217")),
		DiffLineNo:      fg("242"),
		Notice:          fg("179"),
		Stats:           fg("244"),
		Shadow:          fg("244"),
		InlineCode:      fg("180").Background(lipgloss.Color("235")),
	}
}
