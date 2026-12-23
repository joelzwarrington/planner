package tui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// A model keeps its theme when the background of the terminal becomes known.
func TestThemeIsUsed(t *testing.T) {
	m := idle(t)
	m.theme.Light.Primary = lipgloss.Color("#010203")
	m.theme.Dark.Primary = lipgloss.Color("#040506")
	for background, want := range map[color.Color]string{
		lipgloss.Color("#FFFFFF"): "48;2;1;2;3",
		lipgloss.Color("#000000"): "48;2;4;5;6",
	} {
		if view := update(t, m, tea.BackgroundColorMsg{Color: background}).View().Content; !strings.Contains(view, want) {
			t.Errorf("on %v: %q isn't in %q", background, want, view)
		}
	}
}
