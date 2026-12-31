package tui

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"

	"joelw.dev/planner/internal/planner"
)

// helpKey shows all keys, or only those that fit on a line again. It works wherever
// something else can be typed, so it isn't a letter.
var helpKey = key.NewBinding(key.WithKeys("ctrl+g"), key.WithHelp("ctrl+g", "help"))

// keyMap has the keys of the main view, and those that work in both of its modes. In
// the calendar, the viewport's keys move between days, weeks and months.
type keyMap struct {
	viewport.KeyMap
	// These are for the calendar.
	PreviousItem key.Binding // on the selected day
	NextItem     key.Binding
	Today        key.Binding

	New      key.Binding
	Edit     key.Binding
	Done     key.Binding
	Undo     key.Binding
	Delete   key.Binding
	Copy     key.Binding
	Switch   key.Binding // to the editor
	Mode     key.Binding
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
		KeyMap:       scroll,
		PreviousItem: key.NewBinding(key.WithKeys("shift+up", "K"), key.WithHelp("shift+↑/K", "previous item")),
		NextItem:     key.NewBinding(key.WithKeys("shift+down", "J"), key.WithHelp("shift+↓/J", "next item")),
		Today:        key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "today")),
		New:          key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
		Edit:         key.NewBinding(key.WithKeys("e", "enter"), key.WithHelp("e", "edit")),
		Done:         key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "done")),
		Undo:         key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "undo")),
		Delete:       key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
		Copy:         key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "copy")),
		Switch:       key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "focus editor")),
		Mode:         key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "mode")),
		Search:       key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Commands:     key.NewBinding(key.WithKeys(commandPrefix), key.WithHelp(commandPrefix, "commands")),
		Sync:         key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "sync")),
		Help:         helpKey,
		Quit:         quitKey,
	}
}

// ShortHelp has the keys that matter most first, as those before Help are left out if
// there is no room for them. Those to sync and quit are only in FullHelp.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Switch, k.Mode, k.New, k.Edit, k.Done, k.Undo, k.Delete, k.Copy, k.NextItem, k.Commands, k.Search, k.Help}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Switch, k.Mode, k.Commands, k.Search, k.Sync, k.Help, k.Quit},
		{k.New, k.Edit, k.Done, k.Delete, k.Copy, k.Undo},
		{k.Left, k.Right, k.Up, k.Down, k.PageUp, k.PageDown, k.Today},
		{k.PreviousItem, k.NextItem},
	}
}

// formKeyMap has the keys that work in the editor, where others are for typing.
type formKeyMap struct {
	Save   key.Binding
	Add    key.Binding // only for the help, as it's typed
	Cancel key.Binding
	Switch key.Binding // to the main view
	Mode   key.Binding // of the main view
	Help   key.Binding
	Quit   key.Binding

	// These are for the picker, instead of those above.
	Choose key.Binding // only for the help
	Pick   key.Binding
	Close  key.Binding
}

func newFormKeyMap() formKeyMap {
	return formKeyMap{
		Save:   key.NewBinding(key.WithKeys("enter", "ctrl+s"), key.WithHelp("enter", "save")),
		Add:    key.NewBinding(key.WithKeys(planner.MenuPrefix), key.WithHelp(planner.MenuPrefix, "add")),
		Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "discard")),
		Switch: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "focus list")),
		Mode:   key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "mode")),
		Help:   helpKey,
		Quit:   quitKey,
		Choose: key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "choose")),
		Pick:   key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "pick")),
		Close:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
	}
}

func (k formKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Pick, k.Choose, k.Close, k.Switch, k.Mode, k.Save, k.Cancel, k.Add, k.Help}
}

// FullHelp also has what can be typed to pick a value, and keys of the input.
func (k formKeyMap) FullHelp() [][]key.Binding {
	about := func(keys, desc string) key.Binding {
		return key.NewBinding(key.WithKeys(keys), key.WithHelp(keys, desc))
	}
	return [][]key.Binding{
		{k.Switch, k.Mode, k.Save, k.Cancel, k.Help, k.Quit},
		{k.Add, about("+", "project"), about("@", "context")},
		{about("alt+←/→", "move by word"), about("ctrl+w", "delete word"), about("ctrl+u", "delete to start"), about("ctrl+k", "delete to end")},
	}
}

// connectKeyMap has the keys that work while setting up syncing.
type connectKeyMap struct {
	Choose  key.Binding // only for the help, as keyMap has these
	Confirm key.Binding
	Cancel  key.Binding
	Help    key.Binding
	Quit    key.Binding
}

func newConnectKeyMap() connectKeyMap {
	return connectKeyMap{
		Choose:  key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "choose")),
		Confirm: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "sync")),
		Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Help:    helpKey,
		Quit:    quitKey,
	}
}

func (k connectKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Choose, k.Confirm, k.Cancel, k.Help}
}

func (k connectKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Choose, k.Confirm, k.Cancel}, {k.Help, k.Quit}}
}

// quitKeyMap has the keys that work when asking to confirm quitting.
type quitKeyMap struct {
	Switch  key.Binding
	Confirm key.Binding // what's selected
	Yes     key.Binding
	No      key.Binding
	Quit    key.Binding
}

func newQuitKeyMap() quitKeyMap {
	return quitKeyMap{
		Switch:  key.NewBinding(key.WithKeys("left", "right", "tab", "shift+tab"), key.WithHelp("←/→", "choose")),
		Confirm: key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter", "confirm")),
		Yes:     key.NewBinding(key.WithKeys("y", "Y"), key.WithHelp("y", "quit")),
		No:      key.NewBinding(key.WithKeys("n", "N", "esc"), key.WithHelp("esc", "cancel")),
		Quit:    quitKey,
	}
}

func (k quitKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Confirm, k.No, k.Switch, k.Yes}
}

func (k quitKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

// deleteKeyMap has the keys that work when asking to confirm a deletion.
type deleteKeyMap struct {
	Confirm key.Binding
	Cancel  key.Binding
}

func newDeleteKeyMap() deleteKeyMap {
	return deleteKeyMap{
		Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "delete")),
		Cancel:  key.NewBinding(key.WithKeys("esc", "n", "q"), key.WithHelp("esc", "cancel")),
	}
}

func (k deleteKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Confirm, k.Cancel} }

func (k deleteKeyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

// aboutKeyMap has the keys that work in the about page.
type aboutKeyMap struct {
	Close key.Binding
	Help  key.Binding
	Quit  key.Binding
}

func newAboutKeyMap() aboutKeyMap {
	return aboutKeyMap{
		Close: key.NewBinding(key.WithKeys("esc", "enter", "q"), key.WithHelp("esc", "close")),
		Help:  helpKey,
		Quit:  quitKey,
	}
}

func (k aboutKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Close, k.Help} }

func (k aboutKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Close}, {k.Help, k.Quit}}
}

// searchKeyMap has the keys of the palette, along with those that work everywhere.
type searchKeyMap struct{ palette *paletteModel }

func (k searchKeyMap) ShortHelp() []key.Binding { return append(k.palette.ShortHelp(), helpKey) }

func (k searchKeyMap) FullHelp() [][]key.Binding {
	return append(k.palette.FullHelp(), []key.Binding{helpKey, quitKey})
}

// createKeyMap has the keys that work when asking to create the files.
type createKeyMap struct {
	Create   key.Binding
	Examples key.Binding // creates them with example items
	Help     key.Binding
	Quit     key.Binding
}

func newCreateKeyMap() createKeyMap {
	return createKeyMap{
		Create:   key.NewBinding(key.WithKeys("n", "enter"), key.WithHelp("n", "new space")),
		Examples: key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "new space with examples")),
		Help:     helpKey,
		Quit:     quitKey,
	}
}

func (k createKeyMap) ShortHelp() []key.Binding { return []key.Binding{k.Create, k.Examples, k.Help} }

func (k createKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Create, k.Examples}, {k.Help, k.Quit}}
}
