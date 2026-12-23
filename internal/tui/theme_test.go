package tui

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestDefaultThemeIsComplete(t *testing.T) {
	for _, isDark := range []bool{true, false} {
		v := reflect.ValueOf(defaultTheme().tokens(isDark))
		for i := range v.NumField() {
			if v.Field(i).IsNil() {
				t.Errorf("dark %v: %s has no color", isDark, v.Type().Field(i).Name)
			}
		}
	}
}

// A model keeps its theme when the background of the terminal becomes known.
func TestThemeIsUsed(t *testing.T) {
	m := idle(t)
	m.theme.light.primary = lipgloss.Color("#010203")
	m.theme.dark.primary = lipgloss.Color("#040506")
	for background, want := range map[color.Color]string{
		lipgloss.Color("#FFFFFF"): "48;2;1;2;3",
		lipgloss.Color("#000000"): "48;2;4;5;6",
	} {
		if view := update(t, m, tea.BackgroundColorMsg{Color: background}).View().Content; !strings.Contains(view, want) {
			t.Errorf("on %v: %q isn't in %q", background, want, view)
		}
	}
}
