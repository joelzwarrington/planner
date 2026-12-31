// Package theme has the colors that planner uses in a terminal.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme has the colors for each background that a terminal can have.
type Theme struct {
	Name, About string

	Light, Dark Tokens
}

// Tokens are colors named by what they're for. Styles are made from these, so
// that a theme is the only place with colors.
type Tokens struct {
	Text  color.Color // on a surface, as other text has the terminal's own color
	Muted color.Color // for text that matters less

	Border, BorderFocused  color.Color
	Surface, SurfaceStrong color.Color // behind messages, and their labels

	Primary, OnPrimary color.Color // for headings, labels and what's selected
	Secondary          color.Color // for projects
	Tertiary           color.Color // for contexts

	// These are for an item in a list, where its title matters most.
	ListPriority, ListProject, ListContext color.Color

	// These are for text and symbols, or behind text that has the On color.
	Info                       color.Color // for dates
	Success, OnSuccess         color.Color
	Warning                    color.Color // also for priorities
	Destructive, OnDestructive color.Color // for errors and overdue tasks
}

// Tokens returns the colors for a background.
func (t Theme) Tokens(isDark bool) Tokens {
	if isDark {
		return t.Dark
	}
	return t.Light
}

// All returns the themes to choose from, starting with the default.
func All() []Theme { return []Theme{Default(), Mono()} }

// Default is the theme for users who haven't chosen one.
func Default() Theme { return vivid() }

// Mono is black, white and grays. Styles don't rely on color alone, so that what
// matters still stands out.
func Mono() Theme {
	return Theme{
		Name:  "mono",
		About: "Black, white and grays",
		Light: Tokens{
			Text:          lipgloss.Color("#000000"),
			Muted:         lipgloss.Color("#767676"),
			Border:        lipgloss.Color("#767676"),
			BorderFocused: lipgloss.Color("#000000"),
			Surface:       lipgloss.Color("#E6E6E6"),
			SurfaceStrong: lipgloss.Color("#D0D0D0"),
			Primary:       lipgloss.Color("#000000"),
			OnPrimary:     lipgloss.Color("#FFFFFF"),
			Secondary:     lipgloss.Color("#000000"),
			Tertiary:      lipgloss.Color("#595959"),
			ListPriority:  lipgloss.Color("#000000"),
			ListProject:   lipgloss.Color("#767676"),
			ListContext:   lipgloss.Color("#767676"),
			Info:          lipgloss.Color("#444444"),
			Success:       lipgloss.Color("#595959"),
			OnSuccess:     lipgloss.Color("#FFFFFF"),
			Warning:       lipgloss.Color("#000000"),
			Destructive:   lipgloss.Color("#000000"),
			OnDestructive: lipgloss.Color("#FFFFFF"),
		},
		Dark: Tokens{
			Text:          lipgloss.Color("#FFFFFF"),
			Muted:         lipgloss.Color("#8C8C8C"),
			Border:        lipgloss.Color("#8C8C8C"),
			BorderFocused: lipgloss.Color("#FFFFFF"),
			Surface:       lipgloss.Color("#303030"),
			SurfaceStrong: lipgloss.Color("#4A4A4A"),
			Primary:       lipgloss.Color("#FFFFFF"),
			OnPrimary:     lipgloss.Color("#000000"),
			Secondary:     lipgloss.Color("#FFFFFF"),
			Tertiary:      lipgloss.Color("#B0B0B0"),
			ListPriority:  lipgloss.Color("#FFFFFF"),
			ListProject:   lipgloss.Color("#8C8C8C"),
			ListContext:   lipgloss.Color("#8C8C8C"),
			Info:          lipgloss.Color("#C4C4C4"),
			Success:       lipgloss.Color("#B0B0B0"),
			OnSuccess:     lipgloss.Color("#000000"),
			Warning:       lipgloss.Color("#FFFFFF"),
			Destructive:   lipgloss.Color("#FFFFFF"),
			OnDestructive: lipgloss.Color("#000000"),
		},
	}
}
