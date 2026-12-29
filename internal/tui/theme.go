package tui

import (
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

// applyTheme makes the styles from the theme, for the background of the terminal.
func (m *model) applyTheme() { m.styles = newStyles(m.theme.Tokens(m.isDark)) }

// themeActions returns actions to switch to each of the themes.
func themeActions() []paletteItem {
	var items []paletteItem
	for _, t := range theme.All() {
		items = append(items, action{name: "Theme: " + t.Name, about: t.About, run: func(m *model) tea.Cmd {
			m.theme = t
			m.applyTheme()
			m.layout()
			return saveTheme(t.Name)
		}})
	}
	return items
}

type themeSavedMsg struct {
	name string
	err  error
}

// saveTheme returns a command that saves the user's choice of theme. That's for all
// directories, unless this one has its own, which would still be used otherwise.
func saveTheme(name string) tea.Cmd {
	return func() tea.Msg {
		_, here, err := planner.ThemeName()
		if err == nil {
			err = planner.SaveThemeName(name, here)
		}
		return themeSavedMsg{name, err}
	}
}
