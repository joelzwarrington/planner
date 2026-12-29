package theme

import "charm.land/lipgloss/v2"

// vivid has a color of its own for each part of an item.
func vivid() Theme {
	return Theme{
		Name:  "vivid",
		About: "Violet, with a color for each part of an item",
		Light: Tokens{
			Text:          lipgloss.Color("#1F1A33"),
			Muted:         lipgloss.Color("#6B6580"),
			Border:        lipgloss.Color("#8A82A6"),
			BorderFocused: lipgloss.Color("#6B3FD4"),
			Surface:       lipgloss.Color("#ECE7FA"),
			SurfaceStrong: lipgloss.Color("#D6CCF4"),
			Primary:       lipgloss.Color("#6B3FD4"),
			OnPrimary:     lipgloss.Color("#FFFFFF"),
			Secondary:     lipgloss.Color("#00756A"),
			Tertiary:      lipgloss.Color("#B3207A"),
			ListPriority:  lipgloss.Color("#945200"),
			ListProject:   lipgloss.Color("#00756A"),
			ListContext:   lipgloss.Color("#B3207A"),
			Info:          lipgloss.Color("#1662B8"),
			Success:       lipgloss.Color("#1F7A35"),
			OnSuccess:     lipgloss.Color("#FFFFFF"),
			Warning:       lipgloss.Color("#945200"),
			Destructive:   lipgloss.Color("#C4213A"),
			OnDestructive: lipgloss.Color("#FFFFFF"),
		},
		Dark: Tokens{
			Text:          lipgloss.Color("#F4F0FF"),
			Muted:         lipgloss.Color("#9A94B0"),
			Border:        lipgloss.Color("#6E6790"),
			BorderFocused: lipgloss.Color("#B79CFF"),
			Surface:       lipgloss.Color("#2F2A45"),
			SurfaceStrong: lipgloss.Color("#4A4270"),
			Primary:       lipgloss.Color("#B79CFF"),
			OnPrimary:     lipgloss.Color("#1B1530"),
			Secondary:     lipgloss.Color("#5FD7C4"),
			Tertiary:      lipgloss.Color("#FF9BD2"),
			ListPriority:  lipgloss.Color("#FFC857"),
			ListProject:   lipgloss.Color("#5FD7C4"),
			ListContext:   lipgloss.Color("#FF9BD2"),
			Info:          lipgloss.Color("#7CC4FF"),
			Success:       lipgloss.Color("#7EE08A"),
			OnSuccess:     lipgloss.Color("#0D2A12"),
			Warning:       lipgloss.Color("#FFC857"),
			Destructive:   lipgloss.Color("#FF7A85"),
			OnDestructive: lipgloss.Color("#33060B"),
		},
	}
}
