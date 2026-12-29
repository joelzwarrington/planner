package tui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/theme"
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

func TestSwitchTheme(t *testing.T) {
	newHome(t)
	t.Chdir(t.TempDir())
	m := update(t, idle(t), tea.BackgroundColorMsg{Color: lipgloss.Color("#FFFFFF")}, press(">"))
	m = typeText(t, m, "vivid")
	chosen, cmd := m.Update(enter)
	m = chosen.(model)
	if want := "48;2;107;63;212"; m.palette != nil || !strings.Contains(m.View().Content, want) {
		t.Errorf("%q isn't in %q", want, m.View().Content)
	}
	m = update(t, m, cmd())
	shows(t, m, "Theme set to vivid")
	if got, err := theme.Load(); err != nil || got.Name != "vivid" {
		t.Errorf("saved %q, error %v", got.Name, err)
	}
}

func TestListColors(t *testing.T) {
	m := update(t, idle(t), loaded("(A) Call Mom +Family @phone"))
	m.theme, _ = theme.Find("vivid")
	view := update(t, m, tea.BackgroundColorMsg{Color: lipgloss.Color("#FFFFFF")}).View().Content
	for word, want := range map[string]string{"(A)": "38;2;148;82;0;1m(A)", "+Family": "38;2;0;117;106m+Family", "@phone": "38;2;179;32;122m@phone"} {
		if !strings.Contains(view, want) {
			t.Errorf("%s isn't in its own color: %q", word, view)
		}
	}
}
