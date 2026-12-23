package theme

import (
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
)

// LineStyles returns the styles for the parts of an item's line. Parts that aren't
// in it have none. They still differ if the tokens have no colors.
func (t Tokens) LineStyles() map[planner.LineKind]lipgloss.Style {
	style := lipgloss.NewStyle()
	return map[planner.LineKind]lipgloss.Style{
		planner.LineDone:      style.Foreground(t.Muted),
		planner.LinePriority:  style.Foreground(t.Warning).Bold(true),
		planner.LineDate:      style.Foreground(t.Info),
		planner.LineProject:   style.Foreground(t.Secondary).Italic(true),
		planner.LineContext:   style.Foreground(t.Tertiary).Italic(true),
		planner.LineAttribute: style.Foreground(t.Primary),
		planner.LineTag:       style.Foreground(t.Muted),
	}
}
