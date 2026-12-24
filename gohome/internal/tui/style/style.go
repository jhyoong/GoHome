package style

import "charm.land/lipgloss/v2"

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
	StatusBar, Notification              lipgloss.Style
	PanelApproval, PanelSudo             lipgloss.Style // the title line of a prompt
	PanelQuestion, PanelInfo             lipgloss.Style
	PanelBand                            lipgloss.Style // background only
	PanelBadge                           lipgloss.Style // the open question on the title line
	TabBadge                             lipgloss.Style // "!" on the tab of a session with a prompt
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
		StatusBar:       fg("8").Background(lipgloss.Color("0")),
		Notification:    fg("11"),
		PanelApproval:   fg("179"),
		PanelSudo:       fg("203"),
		PanelQuestion:   fg("75"),
		PanelInfo:       fg("244"),
		PanelBand:       bg("235"),
		PanelBadge:      bg("75").Foreground(lipgloss.Color("235")).Bold(true),
		TabBadge:        bg("179").Foreground(lipgloss.Color("235")).Bold(true),
	}
}
