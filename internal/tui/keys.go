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
	return []key.Binding{k.New, k.Edit, k.Done, k.Undo, k.Delete, k.Switch, k.Search, k.Sync, k.Quit, k.Commands}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Left, k.Right, k.Up, k.Down, k.PageUp, k.PageDown, k.Today},
		{k.New, k.Edit, k.Done, k.Undo, k.Delete},
		{k.Switch, k.Back, k.Search, k.Commands, k.Sync, k.Help, k.Quit},
	}
}

// formKeyMap has the keys that work in a form, where others are for typing.
type formKeyMap struct {
	Next     key.Binding // huh handles this and Previous
	Previous key.Binding
	Save     key.Binding
	Raw      key.Binding // switches between the fields and the text in the file
	Cancel   key.Binding
	Quit     key.Binding
}

func newFormKeyMap() formKeyMap {
	return formKeyMap{
		Next:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "next")),
		Previous: key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "back")),
		Save:     key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save")),
		Raw:      key.NewBinding(key.WithKeys("ctrl+r"), key.WithHelp("ctrl+r", "raw")),
		Cancel:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Quit:     key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}
}

// ShortHelp leaves out Quit, for which there's no room. The last ones are cut off
// in a narrow terminal.
func (k formKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Next, k.Save, k.Raw, k.Cancel, k.Previous}
}

func (k formKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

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
