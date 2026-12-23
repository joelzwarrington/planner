package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// theme has the colors for each background that a terminal can have.
type theme struct {
	light, dark tokens
}

// tokens are colors named by what they're for. Views use styles, which are made
// from these, so that a theme is the only place with colors.
type tokens struct {
	text  color.Color // on a surface, as other text has the terminal's own color
	muted color.Color // for text that matters less

	border, borderFocused  color.Color
	surface, surfaceStrong color.Color // behind the status bar, and its help

	primary, onPrimary color.Color // for headings, labels and what's selected
	secondary          color.Color // for projects
	tertiary           color.Color // for contexts

	info                       color.Color // for dates
	success, onSuccess         color.Color
	warning                    color.Color // for priorities
	destructive, onDestructive color.Color // for errors and overdue tasks
}

// tokens returns the colors for a background.
func (t theme) tokens(isDark bool) tokens {
	if isDark {
		return t.dark
	}
	return t.light
}

// defaultTheme is black, white and grays, like the website. Styles don't rely on
// color alone, so that what matters still stands out.
func defaultTheme() theme {
	return theme{
		light: tokens{
			text:          lipgloss.Color("#000000"),
			muted:         lipgloss.Color("#767676"),
			border:        lipgloss.Color("#767676"),
			borderFocused: lipgloss.Color("#000000"),
			surface:       lipgloss.Color("#E6E6E6"),
			surfaceStrong: lipgloss.Color("#D0D0D0"),
			primary:       lipgloss.Color("#000000"),
			onPrimary:     lipgloss.Color("#FFFFFF"),
			secondary:     lipgloss.Color("#000000"),
			tertiary:      lipgloss.Color("#595959"),
			info:          lipgloss.Color("#444444"),
			success:       lipgloss.Color("#BDBDBD"),
			onSuccess:     lipgloss.Color("#000000"),
			warning:       lipgloss.Color("#000000"),
			destructive:   lipgloss.Color("#000000"),
			onDestructive: lipgloss.Color("#FFFFFF"),
		},
		dark: tokens{
			text:          lipgloss.Color("#FFFFFF"),
			muted:         lipgloss.Color("#8C8C8C"),
			border:        lipgloss.Color("#8C8C8C"),
			borderFocused: lipgloss.Color("#FFFFFF"),
			surface:       lipgloss.Color("#303030"),
			surfaceStrong: lipgloss.Color("#4A4A4A"),
			primary:       lipgloss.Color("#FFFFFF"),
			onPrimary:     lipgloss.Color("#000000"),
			secondary:     lipgloss.Color("#FFFFFF"),
			tertiary:      lipgloss.Color("#B0B0B0"),
			info:          lipgloss.Color("#C4C4C4"),
			success:       lipgloss.Color("#5A5A5A"),
			onSuccess:     lipgloss.Color("#FFFFFF"),
			warning:       lipgloss.Color("#FFFFFF"),
			destructive:   lipgloss.Color("#FFFFFF"),
			onDestructive: lipgloss.Color("#000000"),
		},
	}
}
