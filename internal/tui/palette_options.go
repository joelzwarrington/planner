package tui

import (
	"charm.land/bubbles/v2/paginator"
	tea "charm.land/bubbletea/v2"
)

// paletteOption configures a paletteModel. Apply with newPalette(...paletteOption).
type paletteOption func(*paletteModel)

// withPaletteModes replaces the default empty mode with the supplied modes,
// in priority order — the first whose Match returns true wins. Make
// the last entry a fallback (Match: nil) so some mode always applies.
func withPaletteModes(modes ...paletteMode) paletteOption {
	return func(m *paletteModel) { m.modes = modes }
}

// withPaletteTitle sets the optional section header rendered above the input.
// Pass an empty string (the default) for no title row.
func withPaletteTitle(s string) paletteOption {
	return func(m *paletteModel) { m.title = s }
}

// withPalettePlaceholder sets the default hint text shown in the input while
// it's empty. Modes can override this for their own context via
// paletteMode.Placeholder.
func withPalettePlaceholder(s string) paletteOption {
	return func(m *paletteModel) { m.placeholder = s }
}

// withPaletteEmptyMessage sets the default text shown in place of the item
// list when the user has typed a query but the active mode returns
// no candidates. Modes can override this for their own context via
// paletteMode.EmptyMessage. The message is suppressed while a search is in
// flight (the spinner is the loading indicator) and while a facet
// completion is active.
func withPaletteEmptyMessage(s string) paletteOption {
	return func(m *paletteModel) { m.emptyMessage = s }
}

// withPaletteHelp toggles the short-help row at the bottom of the palette.
// On by default.
func withPaletteHelp(show bool) paletteOption {
	return func(m *paletteModel) { m.showHelp = show }
}

// withPaletteDelegate overrides the paletteItemDelegate used to render items.
func withPaletteDelegate(d paletteItemDelegate) paletteOption {
	return func(m *paletteModel) { m.delegate = d }
}

// withPaletteOnExecute registers a callback fired synchronously inside the
// palette's Update when the user presses Execute (Enter) on a
// highlighted item. The returned tea.Cmd is batched alongside the
// paletteSelectedMsg dispatch and any paletteCommand.Run() cmd, so hosts can:
//
//   - read the selected paletteItem without pattern-matching on paletteSelectedMsg;
//   - return a "close overlay" / "dispatch action" cmd in the same
//     tick the keypress was received;
//   - keep paletteCommand.Run chaining cleanly (the hook is additive).
//
// Return nil to opt out of adding a cmd for a particular item.
func withPaletteOnExecute(fn func(paletteItem) tea.Cmd) paletteOption {
	return func(m *paletteModel) { m.onExecute = fn }
}

// withPaletteKeyMap overrides the default keybindings.
func withPaletteKeyMap(km paletteKeyMap) paletteOption {
	return func(m *paletteModel) { m.KeyMap = km }
}

// withPaletteStyles overrides the default visual styles.
func withPaletteStyles(s paletteStyles) paletteOption {
	return func(m *paletteModel) { m.Styles = s }
}

// withPalettePageSize sets a fixed number of items per page. Pass 0 to
// auto-fit to the available terminal height (the default).
func withPalettePageSize(n int) paletteOption {
	return func(m *paletteModel) {
		m.pageSize = n
		if n > 0 {
			m.paginator.PerPage = n
		}
	}
}

// withPalettePaginatorType selects between dot indicators and "1/N" numeric.
func withPalettePaginatorType(t paginator.Type) paletteOption {
	return func(m *paletteModel) { m.paginator.Type = t }
}
