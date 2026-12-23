package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/palette"
	"joelw.dev/planner/todotxt"
)

const (
	paletteWidth    = 60 // at most
	palettePageSize = 6  // at most
	// paletteChrome is how many lines the palette has besides its items: the
	// border, the input, the page and the empty lines between them.
	paletteChrome = 6
)

// The labels that filter what's found, such as in "project:Family".
const (
	labelType     = "type"
	labelProject  = "project"
	labelContext  = "context"
	labelPriority = "priority"
)

var labels = []string{labelType, labelProject, labelContext, labelPriority}

// action is something to choose in the palette.
type action struct {
	name, about string
	run         func(*model) tea.Cmd
	values      map[string][]string // of each label, which commands don't have
}

func (a action) FilterValue() string { return a.name }
func (a action) Title() string       { return a.name }
func (a action) Description() string { return a.about }

// labelValue is a value to choose for a label.
type labelValue struct{ name, about string }

func (v labelValue) FilterValue() string { return v.name }
func (v labelValue) Title() string       { return clean(v.name) }
func (v labelValue) Description() string { return v.about }

// commands are what the palette can run.
var commands = []palette.Item{
	action{name: "New task", about: "Add a task", run: (*model).newTask},
	action{name: "New event", about: "Add an event", run: (*model).newEvent},
	action{name: "About", about: "Show the version and this directory", run: (*model).openAbout},
}

// commandPrefix is what the input starts with to run a command, instead of
// searching.
const commandPrefix = ">"

// openPalette shows the palette, to search the current tasks and events, or to run
// a command once the user types its prefix.
func (m *model) openPalette() tea.Cmd {
	items := append(m.taskActions(), m.eventActions()...)
	facets := labelFacets(items)
	p := palette.New(
		palette.WithHelp(false), // the status bar has the keys
		palette.WithModes(
			palette.Mode{
				Name:         "commands",
				Prompt:       "› ",
				EmptyMessage: "No commands",
				Match:        func(input string) bool { return strings.HasPrefix(input, commandPrefix) },
				Query:        func(input string) string { return strings.TrimSpace(strings.TrimPrefix(input, commandPrefix)) },
				Items: func(_ palette.Model, query string) []palette.Item {
					return palette.FilterFuzzy(commands, query)
				},
			},
			palette.Mode{
				Name:         "search",
				Prompt:       "› ",
				Placeholder:  "Search or filter: type: project: context: priority:",
				EmptyMessage: "Nothing found",
				Facets:       facets,
				Items: func(_ palette.Model, query string) []palette.Item {
					text, wanted := palette.ParseFacets(query, facets)
					return filterWords(filterLabels(items, wanted), text)
				},
			},
		),
	)
	p.KeyMap.Navigate.SetHelp("↑/↓", "choose")
	m.palette = &p
	m.labelPaletteKeys()
	m.layout()
	return m.palette.Focus()
}

// labelPaletteKeys says what the keys do with what's selected.
func (m *model) labelPaletteKeys() {
	keys := &m.palette.KeyMap
	keys.Cancel.SetHelp("esc", "cancel")
	switch {
	case m.palette.Completing():
		keys.Execute.SetHelp("enter", "filter")
		keys.Cancel.SetHelp("esc", "back")
	case strings.HasPrefix(m.palette.Value(), commandPrefix):
		keys.Execute.SetHelp("enter", "run")
	default:
		keys.Execute.SetHelp("enter", "view")
	}
	keys.Execute.SetEnabled(m.palette.Selected() != nil)
}

func (m *model) closePalette() {
	m.palette = nil
	m.layout()
}

// labelFacets completes the labels with the values that items have.
func labelFacets(items []palette.Item) []palette.Facet {
	var facets []palette.Facet
	for _, label := range labels {
		lists := make([][]string, len(items))
		for i, item := range items {
			lists[i] = item.(action).values[label]
		}
		counts := planner.CountNames(lists)
		facets = append(facets, palette.Facet{
			Name: label,
			Desc: "Filter by " + label,
			Items: func(partial string) []palette.Item {
				var found []palette.Item
				for _, c := range counts {
					if strings.Contains(strings.ToLower(c.Name), strings.ToLower(partial)) {
						about := strconv.Itoa(c.Count) + " items"
						if c.Count == 1 {
							about = "1 item"
						}
						found = append(found, labelValue{c.Name, about})
					}
				}
				return found
			},
		})
	}
	return facets
}

// filterLabels returns the items that match all of the wanted labels, by having
// any of the values wanted for each.
func filterLabels(items []palette.Item, wanted map[string][]string) []palette.Item {
	var found []palette.Item
next:
	for _, item := range items {
		for label, values := range wanted {
			if !slices.ContainsFunc(item.(action).values[label], func(has string) bool {
				return slices.ContainsFunc(values, func(want string) bool { return strings.EqualFold(has, want) })
			}) {
				continue next
			}
		}
		found = append(found, item)
	}
	return found
}

// filterWords returns the items that have every word of query. Fuzzy matching
// would find too much in the longer text of tasks and events.
func filterWords(items []palette.Item, query string) []palette.Item {
	words := strings.Fields(strings.ToLower(query))
	var found []palette.Item
next:
	for _, item := range items {
		text := strings.ToLower(item.FilterValue())
		for _, word := range words {
			if !strings.Contains(text, word) {
				continue next
			}
		}
		found = append(found, item)
	}
	return found
}

// taskActions returns actions to go to each of the tasks.
func (m *model) taskActions() []palette.Item {
	var items []palette.Item
	for _, t := range m.tasks {
		title, details := planner.TaskTitle(t)
		about := "Task"
		if t.Done {
			about = "Completed task"
		} else if due, ok := planner.Due(t); ok {
			label, _ := planner.DueLabel(due, m.today)
			about += separated(label)
		}
		values := map[string][]string{labelType: {"task"}, labelProject: t.Projects, labelContext: t.Contexts}
		if t.Priority != todotxt.NoPriority {
			values[labelPriority] = []string{string(rune(t.Priority))}
		}
		items = append(items, action{withDetails(title, details), about, func(m *model) tea.Cmd {
			m.goTo(paneTasks, planner.FindTask(m.tasks, t))
			return nil
		}, values})
	}
	return items
}

// eventActions returns actions to go to the next occurrence of each event.
func (m *model) eventActions() []palette.Item {
	var items []palette.Item
	seen := make(map[int]bool)
	for _, o := range m.events {
		if seen[o.Index] {
			continue
		}
		seen[o.Index] = true
		event := m.calendar[o.Index]
		title, details := planner.EventTitle(o.Event)
		about := "Event" + separated(formatDay(m.today, m.eventDay(o.Event))) + separated(m.eventLabel(o.Event))
		items = append(items, action{withDetails(title, details), about, func(m *model) tea.Cmd {
			index, found := planner.FindEvent(m.calendar, event), -1
			for i, o := range m.events {
				if o.Index == index {
					found = i
					break
				}
			}
			m.goTo(paneEvents, found)
			return nil
		}, map[string][]string{labelType: {"event"}, labelProject: o.Projects, labelContext: o.Contexts}})
	}
	return items
}

func withDetails(title, details string) string {
	return clean(strings.TrimSpace(title + " " + details))
}

// goTo selects an item in a pane, unless its index is negative as it's gone.
func (m *model) goTo(p pane, i int) {
	if i < 0 {
		m.notice = "that was changed or deleted"
		return
	}
	m.saved = nil // the user chose another
	m.focus, m.selected[p] = p, i
	m.layout()
}

func (m model) handlePaletteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == "ctrl+c": // as q is for typing
		return m, tea.Quit
	case key.Matches(msg, m.palette.KeyMap.Cancel) && !m.palette.Completing():
		m.closePalette()
		return m, nil
	case key.Matches(msg, m.palette.KeyMap.Execute) && !m.palette.Completing():
		// This doesn't wait for a palette.SelectedMsg, so that keys pressed right
		// after it go to what was opened.
		chosen, ok := m.palette.Selected().(action)
		if !ok {
			return m, nil
		}
		m.closePalette()
		cmd := chosen.run(&m)
		return m, cmd
	}
	return m.updatePalette(msg)
}

func (m model) updatePalette(msg tea.Msg) (tea.Model, tea.Cmd) {
	p, cmd := m.palette.Update(msg)
	m.palette = &p
	m.labelPaletteKeys()
	return m, cmd
}

// fitPalette applies the styles and the size of the terminal.
func (m *model) fitPalette() {
	delegate := palette.NewDefaultDelegate()
	delegate.Styles.Description = m.styles.muted
	delegate.Styles.SelectedTitle = m.styles.selectedDay
	delegate.Styles.SelectedDesc = m.styles.selectedDay.Bold(false)

	s := palette.DefaultStyles()
	s.Container = m.styles.focusedPane.Padding(0)
	s.Prompt = m.styles.label
	s.Placeholder, s.EmptyMessage, s.Footer = m.styles.muted, m.styles.muted, m.styles.muted
	s.SpinnerLabel, s.FacetHeader = m.styles.muted, m.styles.muted

	room := (m.height - statusHeight - paletteChrome) / delegate.Height()
	for _, apply := range []palette.Option{
		palette.WithDelegate(delegate),
		palette.WithStyles(s),
		palette.WithPageSize(max(1, min(room, palettePageSize))),
	} {
		apply(m.palette)
	}
	m.palette.SetWidth(min(m.width, paletteWidth))
}

// modalLayer returns a view to show over everything but the status bar, such as the
// palette or a form. Its place is based on usualHeight, or on its own height if
// that's 0.
func (m model) modalLayer(view string, usualHeight, height int) *lipgloss.Layer {
	view = lipgloss.NewStyle().MaxHeight(max(1, height)).Render(view)
	viewHeight := lipgloss.Height(view)
	if usualHeight == 0 {
		usualHeight = viewHeight
	}
	x := max(0, m.width-lipgloss.Width(view)) / 2
	y := max(0, min((height-usualHeight)/4, height-viewHeight))
	return lipgloss.NewLayer(view).X(x).Y(y).Z(1)
}
