package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// viewQuestion returns a modal that asks to confirm something, with buttons for the
// keys in [confirmKeyMap]. The warning and hint can be empty, and yes is whether that's
// the selected answer.
func (m model) viewQuestion(question, warning, hint string, yes bool) string {
	button := func(text string, selected bool) string {
		style := m.styles.button
		if selected {
			style = m.styles.selectedDay
		}
		// The first letter is the key for it.
		return style.Render("   ") + style.Underline(true).Render(text[:1]) + style.Render(text[1:]+"   ")
	}
	box := m.styles.focusedPane.Padding(1, 2)
	text := lipgloss.NewStyle().Align(lipgloss.Center).Width(max(1, min(m.width-box.GetHorizontalFrameSize(), 32)))
	rows := []string{text.Render(question)}
	if warning != "" {
		rows = append(rows, text.Inherit(m.styles.alert).Render(warning))
	}
	rows = append(rows, text.Render(button("Yep!", yes)+" "+button("Nope", !yes)))
	if hint != "" {
		rows = append(rows, text.Inherit(m.styles.muted).Render(hint))
	}
	return box.Render(strings.Join(rows, "\n\n"))
}
