package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

// These compare what the user has already with what syncing adds.
var (
	localFeatures = []string{
		"Plain text files you own",
		"Works offline, no account",
		"Supports manual syncing tools",
	}
	syncFeatures = []string{
		"Everything you have now",
		"A website to use them anywhere",
		"Automatic sync across computers",
		"Manage tasks and events in multiple spaces",
	}
)

const (
	offerWidth   = 78 // at most
	syncWidth    = 44 // of the column with syncing, so that nothing in it wraps
	columnsWidth = 76 // at least, to compare them side by side
)

// viewOffer explains what syncing adds before the user has to log in. What matters
// least is left out if it doesn't fit.
func (c *connection) viewOffer(width, height int, s styles) string {
	if width < 1 || height < 1 {
		return ""
	}
	room := min(width, offerWidth)
	wrap := lipgloss.NewStyle().Width(room)
	title := "Sync tasks and events remotely?"
	intro := "Your tasks and calendar are saved in files on this computer. Sync them yourself with git, or let planner do it and use them on the web too."
	if c.linked {
		title = "Log in again to keep syncing?"
		intro = "You're logged out, so changes aren't synced. Your tasks and calendar are still saved in files on this computer."
	}
	heading, about := wrap.Bold(true).Render(title), wrap.Inherit(s.muted).Render(intro)
	features := renderColumn(s.day.Render("With sync"), syncFeatures, room, s)
	if room >= columnsWidth {
		features = lipgloss.JoinHorizontal(lipgloss.Top,
			renderColumn(s.title.Render("On this computer"), localFeatures, room-syncWidth, s),
			renderColumn(s.day.Render("With sync"), syncFeatures, syncWidth, s))
	}
	var failed string
	if c.err != nil {
		failed = wrap.Inherit(s.alert).Render(clean(c.err.Error()))
	}
	var block string
	for _, parts := range [][]string{
		{heading, about, features, failed},
		{heading, features, failed},
		{heading, about, failed},
		{heading, failed},
	} {
		parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
		block = strings.Join(parts, "\n\n")
		if lipgloss.Height(block) <= height {
			break
		}
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, block)
}

func renderColumn(title string, features []string, width int, s styles) string {
	return title + "\n\n" + renderFeatures(features, width, s)
}

func renderFeatures(features []string, width int, s styles) string {
	var rows []string
	for _, f := range features {
		text := lipgloss.NewStyle().Width(max(1, width-2)).Render(f)
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, s.label.Render("✓ "), text))
	}
	return strings.Join(rows, "\n")
}
