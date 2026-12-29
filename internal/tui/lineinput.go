// lineinput.go is a Bubble Tea component to edit a single line of text, which
// wraps when it's long and can have parts in different styles.
package tui

import (
	"strings"
	"unicode"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// lineSpan is the style of the text from byte Start up to End.
type lineSpan struct {
	Start, End int
	Style      lipgloss.Style
}

// lineKeyMap has the keys that move the cursor and delete text.
type lineKeyMap struct {
	Left, Right         key.Binding
	WordLeft, WordRight key.Binding
	Up, Down            key.Binding // between the lines that the text is wrapped to
	Start, End          key.Binding
	DeleteBefore        key.Binding // deletes a character, like DeleteAfter
	DeleteAfter         key.Binding
	DeleteWordBefore    key.Binding
	DeleteWordAfter     key.Binding
	DeleteToStart       key.Binding
	DeleteToEnd         key.Binding
}

// defaultLineKeyMap returns the same keys as those of the Bubbles inputs.
func defaultLineKeyMap() lineKeyMap {
	keys := func(keys ...string) key.Binding { return key.NewBinding(key.WithKeys(keys...)) }
	return lineKeyMap{
		Left:             keys("left", "ctrl+b"),
		Right:            keys("right", "ctrl+f"),
		WordLeft:         keys("alt+left", "ctrl+left", "alt+b"),
		WordRight:        keys("alt+right", "ctrl+right", "alt+f"),
		Up:               keys("up", "ctrl+p"),
		Down:             keys("down", "ctrl+n"),
		Start:            keys("home", "ctrl+a"),
		End:              keys("end", "ctrl+e"),
		DeleteBefore:     keys("backspace", "ctrl+h"),
		DeleteAfter:      keys("delete", "ctrl+d"),
		DeleteWordBefore: keys("alt+backspace", "ctrl+w"),
		DeleteWordAfter:  keys("alt+delete", "alt+d"),
		DeleteToStart:    keys("ctrl+u"),
		DeleteToEnd:      keys("ctrl+k"),
	}
}

// lineInput is the state of the input. Use [newLineInput] to create one.
type lineInput struct {
	KeyMap lineKeyMap
	// Highlight returns the styles for a value, in order and without overlap. Text
	// that isn't in a span has no style. It may be nil.
	Highlight func(value string) []lineSpan

	value     string
	position  int // of the cursor in value, in bytes
	width     int
	maxHeight int
	offset    int // the first line that's shown
	cursor    cursor.Model
	focused   bool
}

// newLineInput returns an empty input that isn't focused.
func newLineInput() lineInput {
	return lineInput{KeyMap: defaultLineKeyMap(), width: 80, cursor: cursor.New()}
}

// Value returns the text.
func (m lineInput) Value() string { return m.value }

// SetValue replaces the text and moves the cursor to the end. Line breaks and other
// control characters become spaces.
func (m *lineInput) SetValue(value string) {
	m.value = sanitize(value)
	m.SetPosition(len(m.value))
}

// Position returns where the cursor is in the value, in bytes.
func (m lineInput) Position() int { return m.position }

// SetPosition moves the cursor to a byte of the value, or to the start of the
// character that has it.
func (m *lineInput) SetPosition(position int) {
	m.position = len(m.value)
	for _, c := range characters(m.value) {
		if position < c.end {
			m.position = c.start
			break
		}
	}
	m.scroll()
}

// SetWidth sets how many columns there are, including one for the cursor.
func (m *lineInput) SetWidth(width int) {
	m.width = max(1, width)
	m.scroll()
}

// SetMaxHeight sets how many lines are shown at once, or 0 for all of them.
func (m *lineInput) SetMaxHeight(height int) {
	m.maxHeight = max(0, height)
	m.scroll()
}

// Height returns how many lines the text needs, which can be more than are shown.
func (m lineInput) Height() int { return len(m.wrap()) }

// Focus makes the input take keys and shows the cursor.
func (m *lineInput) Focus() tea.Cmd {
	m.focused = true
	return m.cursor.Focus()
}

// Blur undoes [lineInput.Focus].
func (m *lineInput) Blur() {
	m.focused = false
	m.cursor.Blur()
}

// Update handles keys and pasted text if the input is focused.
func (m lineInput) Update(msg tea.Msg) (lineInput, tea.Cmd) {
	if !m.focused {
		return m, nil
	}
	value, position := m.value, m.position
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m.insert(msg.Content)
	case tea.KeyPressMsg:
		m.handleKey(msg)
	default:
		var cmd tea.Cmd
		m.cursor, cmd = m.cursor.Update(msg)
		return m, cmd
	}
	if m.value == value && m.position == position {
		return m, nil
	}
	m.scroll()
	return m, m.cursor.Focus() // which shows it while typing
}

func (m *lineInput) handleKey(msg tea.KeyPressMsg) {
	k := m.KeyMap
	switch {
	case key.Matches(msg, k.Left):
		m.position = m.before()
	case key.Matches(msg, k.Right):
		m.position = m.after()
	case key.Matches(msg, k.WordLeft):
		m.position = m.wordBefore()
	case key.Matches(msg, k.WordRight):
		m.position = m.wordAfter()
	case key.Matches(msg, k.Up):
		m.moveLine(-1)
	case key.Matches(msg, k.Down):
		m.moveLine(1)
	case key.Matches(msg, k.Start):
		m.position = 0
	case key.Matches(msg, k.End):
		m.position = len(m.value)
	case key.Matches(msg, k.DeleteBefore):
		m.delete(m.before(), m.position)
	case key.Matches(msg, k.DeleteAfter):
		m.delete(m.position, m.after())
	case key.Matches(msg, k.DeleteWordBefore):
		m.delete(m.wordBefore(), m.position)
	case key.Matches(msg, k.DeleteWordAfter):
		m.delete(m.position, m.wordAfter())
	case key.Matches(msg, k.DeleteToStart):
		m.delete(0, m.position)
	case key.Matches(msg, k.DeleteToEnd):
		m.delete(m.position, len(m.value))
	default:
		m.insert(msg.Text)
	}
}

func (m *lineInput) insert(text string) {
	text = sanitize(text)
	after := m.value[m.position:]
	m.value = m.value[:m.position] + text + after
	// What's inserted can combine with the characters around it.
	m.SetPosition(len(m.value) - len(after))
}

func (m *lineInput) delete(start, end int) {
	m.value = m.value[:start] + m.value[end:]
	m.SetPosition(start)
}

// before returns where the character before the cursor starts.
func (m lineInput) before() int {
	start := 0
	for _, c := range characters(m.value) {
		if c.end > m.position {
			break
		}
		start = c.start
	}
	return start
}

// after returns where the character at the cursor ends.
func (m lineInput) after() int {
	for _, c := range characters(m.value) {
		if c.end > m.position {
			return c.end
		}
	}
	return len(m.value)
}

func (m lineInput) wordBefore() int {
	text := strings.TrimRightFunc(m.value[:m.position], unicode.IsSpace)
	return len(strings.TrimRightFunc(text, isWord))
}

func (m lineInput) wordAfter() int {
	text := strings.TrimLeftFunc(m.value[m.position:], unicode.IsSpace)
	return len(m.value) - len(strings.TrimLeftFunc(text, isWord))
}

func isWord(r rune) bool { return !unicode.IsSpace(r) }

// moveLine moves the cursor up or down, or to the start or end of the text if there
// is no such line.
func (m *lineInput) moveLine(delta int) {
	lines := m.wrap()
	i := m.lineAt(lines)
	column := 0
	for _, c := range lines[i] {
		if c.start < m.position {
			column += c.width
		}
	}
	switch i += delta; {
	case i < 0:
		m.position = 0
		return
	case i >= len(lines):
		m.position = len(m.value)
		return
	}
	for _, c := range lines[i] {
		m.position = c.start
		if column < c.width {
			return
		}
		column -= c.width
	}
	if i == len(lines)-1 {
		m.position = len(m.value)
	}
}

// character is what the user sees as one, at value[start:end].
type character struct {
	start, end int
	width      int
}

func characters(value string) []character {
	var all []character
	for start := 0; start < len(value); {
		c, width := ansi.FirstGraphemeCluster(value[start:], ansi.GraphemeWidth)
		all = append(all, character{start, start + len(c), width})
		start += len(c)
	}
	return all
}

// wrap splits the value into lines, of which there's at least one. Words leave the
// last column empty, so that there's room for a space or the cursor after them.
func (m lineInput) wrap() [][]character {
	lines := [][]character{nil}
	width := 0 // of the last line
	add := func(limit int, chars ...character) {
		total := 0
		for _, c := range chars {
			total += c.width
		}
		if width > 0 && width+total > limit {
			lines, width = append(lines, nil), 0
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], chars...)
		width += total
	}
	limit := max(1, m.width-1)
	all := characters(m.value)
	for len(all) > 0 {
		if m.isSpace(all[0]) {
			add(m.width, all[0])
			all = all[1:]
			continue
		}
		n, total := 0, 0
		for n < len(all) && !m.isSpace(all[n]) {
			total += all[n].width
			n++
		}
		if total <= limit {
			add(limit, all[:n]...)
		} else { // it's too long for any line
			for _, c := range all[:n] {
				add(limit, c)
			}
		}
		all = all[n:]
	}
	if width >= m.width && width > 0 {
		lines = append(lines, nil) // for the cursor
	}
	return lines
}

func (m lineInput) isSpace(c character) bool { return strings.TrimSpace(m.value[c.start:c.end]) == "" }

// lineAt returns the index of the line that the cursor is on.
func (m lineInput) lineAt(lines [][]character) int {
	for i, line := range lines {
		if len(line) > 0 && m.position < line[len(line)-1].end {
			return i
		}
	}
	return len(lines) - 1
}

// scroll shows the line that the cursor is on.
func (m *lineInput) scroll() {
	m.offset = 0
	lines := m.wrap()
	if m.maxHeight == 0 || len(lines) <= m.maxHeight {
		return
	}
	m.offset = max(0, m.lineAt(lines)-m.maxHeight+1)
}

// View returns the lines that are shown.
func (m lineInput) View() string {
	var spans []lineSpan
	if m.Highlight != nil {
		spans = m.Highlight(m.value)
	}
	// styleAt returns the index of the span for a character, or -1.
	styleAt := func(c character) int {
		for i, s := range spans {
			if c.start >= s.Start && c.start < s.End {
				return i
			}
		}
		return -1
	}
	style := func(span int) lipgloss.Style {
		if span < 0 {
			return lipgloss.NewStyle()
		}
		return spans[span].Style
	}

	lines := m.wrap()
	last := len(lines)
	if m.maxHeight > 0 {
		last = min(last, m.offset+m.maxHeight)
	}
	var rows []string
	for i := m.offset; i < last; i++ {
		var row strings.Builder
		line := lines[i]
		for j := 0; j < len(line); {
			span := styleAt(line[j])
			if m.focused && line[j].start == m.position {
				row.WriteString(m.viewCursor(m.value[line[j].start:line[j].end], style(span)))
				j++
				continue
			}
			end := j + 1
			for end < len(line) && styleAt(line[end]) == span && !(m.focused && line[end].start == m.position) {
				end++
			}
			row.WriteString(style(span).Render(m.value[line[j].start:line[end-1].end]))
			j = end
		}
		if m.focused && i == len(lines)-1 && m.position == len(m.value) {
			row.WriteString(m.viewCursor(" ", lipgloss.NewStyle()))
		}
		rows = append(rows, row.String())
	}
	return strings.Join(rows, "\n")
}

func (m lineInput) viewCursor(char string, style lipgloss.Style) string {
	c := m.cursor
	c.TextStyle = style
	c.SetChar(char)
	return c.View()
}

// sanitize keeps text on a line, without characters that could change how the
// terminal shows it.
func sanitize(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", " "), "�")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, text)
}
