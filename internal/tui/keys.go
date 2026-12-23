package tui

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
)

// keyMap has the keys of the focused pane, and those that always work. In the
// calendar, the viewport's keys move between days, weeks and months.
type keyMap struct {
	viewport.KeyMap
	Today    key.Binding // in the calendar
	New      key.Binding
	Edit     key.Binding
	Done     key.Binding
	Undo     key.Binding
	Delete   key.Binding
	Switch   key.Binding
	Back     key.Binding // to the pane before
	Search   key.Binding
	Commands key.Binding
	Sync     key.Binding
	Help     key.Binding
	Quit     key.Binding
}

func newKeyMap() keyMap {
	scroll := viewport.DefaultKeyMap()
	scroll.HalfPageDown.SetKeys("ctrl+d") // as d is to delete
	return keyMap{
		KeyMap:   scroll,
		Today:    key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "today")),
		New:      key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
		Edit:     key.NewBinding(key.WithKeys("e", "enter"), key.WithHelp("e", "edit")),
		Done:     key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "done")),
		Undo:     key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "undo")),
		Delete:   key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
		Switch:   key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next")),
		Back:     key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous")),
		Search:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Commands: key.NewBinding(key.WithKeys(commandPrefix), key.WithHelp(commandPrefix, "commands")),
		Sync:     key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "sync")),
		Help:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:     key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	}
}

// ShortHelp leaves out Help, which is always at the end of the status bar. The last
// ones are left out if there is no room for them.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.New, k.Edit, k.Done, k.Delete, k.Undo, k.Commands, k.Search, k.Switch, k.Sync, k.Quit}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Left, k.Right, k.Up, k.Down, k.PageUp, k.PageDown, k.Today},
		{k.New, k.Edit, k.Done, k.Delete, k.Undo},
		{k.Commands, k.Search, k.Switch, k.Back},
		{k.Sync, k.Help, k.Quit},
	}
}

// formKeyMap has the keys that work in a form, where others are for typing.
type formKeyMap struct {
	Save   key.Binding
	Add    key.Binding // only for the help, as it's typed
	Cancel key.Binding
	Help   key.Binding // as ? is typed
	Quit   key.Binding

	// These are for the picker, instead of those above.
	Choose key.Binding // only for the help
	Pick   key.Binding
	Close  key.Binding
}

func newFormKeyMap() formKeyMap {
	return formKeyMap{
		Save:   key.NewBinding(key.WithKeys("enter", "ctrl+s"), key.WithHelp("enter", "save")),
		Add:    key.NewBinding(key.WithKeys(menuPrefix), key.WithHelp(menuPrefix, "add")),
		Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Help:   key.NewBinding(key.WithKeys("ctrl+g"), key.WithHelp("ctrl+g", "help")),
		Quit:   key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
		Choose: key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "choose")),
		Pick:   key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "pick")),
		Close:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
	}
}

func (k formKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Choose, k.Pick, k.Close, k.Save, k.Add, k.Cancel, k.Help, k.Quit}
}

// FullHelp also has what can be typed to pick a value, and keys of the input.
func (k formKeyMap) FullHelp() [][]key.Binding {
	about := func(keys, desc string) key.Binding {
		return key.NewBinding(key.WithKeys(keys), key.WithHelp(keys, desc))
	}
	return [][]key.Binding{
		{k.Save, k.Cancel, k.Help, k.Quit},
		{k.Add, about("+", "project"), about("@", "context")},
		{about("alt+←/→", "move by word"), about("ctrl+w", "delete word"), about("ctrl+u", "delete to start"), about("ctrl+k", "delete to end")},
	}
}

// connectKeyMap has the keys that work while setting up syncing.
type connectKeyMap struct {
	Choose  key.Binding // only for the help, as keyMap has these
	Confirm key.Binding
	Cancel  key.Binding
	Quit    key.Binding
}

func newConnectKeyMap() connectKeyMap {
	return connectKeyMap{
		Choose:  key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "choose")),
		Confirm: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "sync")),
		Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Quit:    key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}
}

func (k connectKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Choose, k.Confirm, k.Cancel, k.Quit}
}

func (k connectKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

// deleteKeyMap has the keys that work when asking to confirm a deletion.
type deleteKeyMap struct {
	Confirm key.Binding
	Cancel  key.Binding
	Quit    key.Binding
}

func newDeleteKeyMap() deleteKeyMap {
	return deleteKeyMap{
		Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "delete")),
		Cancel:  key.NewBinding(key.WithKeys("esc", "n", "q"), key.WithHelp("esc", "cancel")),
		Quit:    key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}
}

func (k deleteKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Confirm, k.Cancel} }

func (k deleteKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

// aboutKeyMap has the keys that work in the about page.
type aboutKeyMap struct {
	Close key.Binding
	Quit  key.Binding
}

func newAboutKeyMap() aboutKeyMap {
	return aboutKeyMap{
		Close: key.NewBinding(key.WithKeys("esc", "enter", "q"), key.WithHelp("esc", "close")),
		Quit:  key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}
}

func (k aboutKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Close, k.Quit} }

func (k aboutKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

// createKeyMap has the keys that work when asking to create the files.
type createKeyMap struct {
	Create   key.Binding
	Examples key.Binding // creates them with example items
	Quit     key.Binding
}

func newCreateKeyMap() createKeyMap {
	return createKeyMap{
		Create:   key.NewBinding(key.WithKeys("n", "enter"), key.WithHelp("n", "new space")),
		Examples: key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "new space with examples")),
		Quit:     key.NewBinding(key.WithKeys("q", "esc", "ctrl+c"), key.WithHelp("q", "quit")),
	}
}

func (k createKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Create, k.Examples, k.Quit} }

func (k createKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }
