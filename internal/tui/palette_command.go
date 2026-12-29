package tui

import tea "charm.land/bubbletea/v2"

// paletteCommand is a built-in paletteItem for command-style palettes. Implements
// paletteDefaultItem so the paletteDefaultDelegate renders it without extra work,
// and carries an optional Run hook the host can fire on Enter.
type paletteCommand struct {
	ID   string
	Name string
	Desc string
	// Run is invoked when the user selects this command and presses
	// Enter. It may return nil if there's nothing to dispatch.
	Run func() tea.Cmd
}

// FilterValue is what fuzzy matching is performed against.
func (c paletteCommand) FilterValue() string { return c.Name }

// Title is rendered as the primary line by paletteDefaultDelegate.
func (c paletteCommand) Title() string { return c.Name }

// Description is rendered as the secondary line by paletteDefaultDelegate.
func (c paletteCommand) Description() string { return c.Desc }
