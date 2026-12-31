package theme

import "charm.land/lipgloss/v2"

// vivid is black and grays, so that the colors of priorities, projects, contexts and
// overdue tasks stand out.
func vivid() Theme {
	return Theme{
		Name:  "vivid",
		About: "Black and grays, with colors for priorities and labels",
		Light: Tokens{
			Text:          lipgloss.Color("#18181B"),
			Muted:         lipgloss.Color("#6B6B73"),
			Border:        lipgloss.Color("#85858F"),
			BorderFocused: lipgloss.Color("#18181B"),
			Surface:       lipgloss.Color("#EDEDF0"),
			SurfaceStrong: lipgloss.Color("#D9D9DE"),
			Primary:       lipgloss.Color("#18181B"),
			OnPrimary:     lipgloss.Color("#FFFFFF"),
			Secondary:     lipgloss.Color("#0062E0"),
			Tertiary:      lipgloss.Color("#A31FD6"),
			ListPriority:  lipgloss.Color("#B34700"),
			ListProject:   lipgloss.Color("#0062E0"),
			ListContext:   lipgloss.Color("#A31FD6"),
			Info:          lipgloss.Color("#52525B"),
			Success:       lipgloss.Color("#0B7D2B"),
			OnSuccess:     lipgloss.Color("#FFFFFF"),
			Warning:       lipgloss.Color("#B34700"),
			Destructive:   lipgloss.Color("#DB0F2D"),
			OnDestructive: lipgloss.Color("#FFFFFF"),
		},
		Dark: Tokens{
			Text:          lipgloss.Color("#F4F4F5"),
			Muted:         lipgloss.Color("#9C9CA6"),
			Border:        lipgloss.Color("#71717A"),
			BorderFocused: lipgloss.Color("#F4F4F5"),
			Surface:       lipgloss.Color("#27272A"),
			SurfaceStrong: lipgloss.Color("#3F3F46"),
			Primary:       lipgloss.Color("#F4F4F5"),
			OnPrimary:     lipgloss.Color("#18181B"),
			Secondary:     lipgloss.Color("#5CB8FF"),
			Tertiary:      lipgloss.Color("#DD8AFF"),
			ListPriority:  lipgloss.Color("#FFB800"),
			ListProject:   lipgloss.Color("#5CB8FF"),
			ListContext:   lipgloss.Color("#DD8AFF"),
			Info:          lipgloss.Color("#B4B4BD"),
			Success:       lipgloss.Color("#4DEB7A"),
			OnSuccess:     lipgloss.Color("#04260F"),
			Warning:       lipgloss.Color("#FFB800"),
			Destructive:   lipgloss.Color("#FF6673"),
			OnDestructive: lipgloss.Color("#330209"),
		},
	}
}
