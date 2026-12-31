package cli

import (
	"io"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"joelw.dev/planner/internal/planner"
)

// Styles are for the output of a command. Render items with them to pass to
// [WriteRows], which leaves out what the output doesn't support.
type Styles struct {
	muted lipgloss.Style
	line  map[planner.LineKind]lipgloss.Style
}

// NewStyles returns the styles for w, which is an output of a command.
func NewStyles(w io.Writer) Styles {
	t, _ := Tokens(w) // without colors, there's still bold and italic
	return Styles{muted: lipgloss.NewStyle().Foreground(t.Muted), line: t.LineStyles()}
}

// Muted renders text that matters less, such as an item that's done.
func (s Styles) Muted(text string) string { return s.muted.Render(clean(text)) }

// Number renders the number of the item at an index.
func (s Styles) Number(i int) string { return s.Muted(strconv.Itoa(i + 1)) }

// Date renders a date or time.
func (s Styles) Date(text string) string { return s.line[planner.LineDate].Render(text) }

// Line renders the parts of an item's line in their own styles.
func (s Styles) Line(format planner.LineFormat, line string) string {
	line = clean(line)
	var b strings.Builder
	last := 0
	for _, p := range format.Parts(line) {
		if style, ok := s.line[p.Kind]; ok {
			b.WriteString(line[last:p.Start])
			b.WriteString(style.Render(line[p.Start:p.End]))
			last = p.End
		}
	}
	b.WriteString(line[last:])
	return b.String()
}

// WriteRows writes rows of styled text, with their columns lined up.
func WriteRows(w io.Writer, rows [][]string) error {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], lipgloss.Width(cell))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		for i, cell := range row {
			b.WriteString(cell)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(cell)+2))
			}
		}
		b.WriteByte('\n')
	}
	_, err := lipgloss.Fprint(w, b.String())
	return err
}
