package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

// lineForm is the form below the list, which adds or changes an item as its line in
// the file, like the editor of the terminal UI.
type lineForm struct {
	Line  string
	Focus bool

	// These are for changing an item.
	Kind     string // empty for a new one
	ID       string
	Replaces string // the date of the occurrence that an event takes the place of
	Revision string // that the user saw
	Original string // what the line was
	Current  string // the line, if someone else changed it
	Name     string
	Repeats  bool
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

func readLineForm(r *http.Request, kind string) lineForm {
	return lineForm{
		// It only has line breaks if they're pasted. Other spaces can be in quotes.
		Line:     strings.TrimSpace(lineBreaks.Replace(r.PostFormValue("line"))),
		Focus:    true,
		Kind:     kind,
		ID:       r.PathValue("id"),
		Replaces: r.FormValue("replaces"),
		Revision: r.PostFormValue("revision"),
	}
}

// describe sets what's shown about the item that the form changes.
func (f *lineForm) describe(item syncer.Item) error {
	if f.Kind == planner.KindTasks {
		t := todotxt.ParseTask(item.Text)
		f.Original = planner.TaskText(t)
		f.Name, _ = planner.TaskTitle(t)
		return nil
	}
	events, i, err := findEvent(item, f.Replaces)
	if err != nil {
		return err
	}
	f.Original = planner.EventText(events[i])
	f.Name, _ = planner.EventTitle(events[i])
	f.Repeats = events[i].Repeat != nil || len(events[i].Also) > 0
	return nil
}

// Action returns the path that the form is sent to.
func (f lineForm) Action(spaceID string) string {
	if f.Kind == "" {
		return spacePath(spaceID)
	}
	return itemRef{Kind: f.Kind, ID: f.ID, Replaces: f.Replaces}.in(spaceID).Href
}

func (f lineForm) IsEvent() bool {
	return f.Kind == planner.KindEvents || f.Kind == "" && planner.IsEventLine(f.Line)
}

// Heading says what the form changes. It's empty for a new item.
func (f lineForm) Heading() string {
	switch {
	case f.Kind == "":
		return ""
	case f.Kind == planner.KindTasks:
		return "Edit task"
	case f.Repeats:
		return "Edit event and all its repeats"
	case f.Replaces != "":
		return "Edit the event that was on " + f.Replaces + ", without its other repeats"
	}
	return "Edit event"
}

func (f lineForm) Fields() []lineField {
	return lineFields(formatOf(f.Kind, f.Line, f.Replaces, time.Time{}))
}

// formatOf returns the format for a line of an item of a kind, or a new one if
// that's empty.
func formatOf(kind, line, replaces string, today time.Time) planner.LineFormat {
	var f planner.LineFormat
	switch kind {
	case planner.KindTasks:
		f = planner.TaskLine()
	case planner.KindEvents:
		date, _ := time.Parse(time.DateOnly, replaces) // zero if it doesn't
		f = planner.EventLine(calendartxt.Event{Replaces: date})
	default:
		f = planner.NewLine(line)
	}
	f.Today = today
	return f
}

// resolveDue replaces a due date of today or tomorrow, as those would be the
// server's instead of the user's.
func resolveDue(line string, today time.Time) string {
	for _, p := range slices.Backward(planner.TaskLine().Parts(line)) {
		if p.Key != "due" {
			continue
		}
		start := p.Start + len("due:")
		switch strings.ToLower(line[start:p.End]) {
		case "today":
			line = line[:start] + planner.FormatDate(today) + line[p.End:]
		case "tomorrow":
			line = line[:start] + planner.FormatDate(today.AddDate(0, 0, 1)) + line[p.End:]
		}
	}
	return line
}

// lineError makes an error with a line one that [formError] can tell the user about.
func lineError(err error) error {
	return badRequest("%s", strings.ReplaceAll(err.Error(), "calendartxt: ", ""))
}

// formError returns what to tell the user about an error with what they wrote. It
// reports false for other errors.
func formError(err error) (string, bool) {
	if e, ok := errors.AsType[*statusError](err); ok {
		return "That can't be saved: " + e.message + ".", true
	}
	return "", false
}

// checked returns the line to save.
func (f lineForm) checked(today time.Time) (string, error) {
	line := f.Line
	if !f.IsEvent() {
		line = resolveDue(line, today)
	}
	if _, err := formatOf(f.Kind, line, f.Replaces, today).Describe(line); err != nil {
		return "", lineError(err)
	}
	return line, nil
}

// addItem adds the task or event that a line describes.
func (s *Server) addItem(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	form := readLineForm(r, "")
	id, err := s.createFromLine(r, userID, spaceID, form)
	if message, ok := formError(err); ok {
		return s.renderList(w, r, userID, spaceID, http.StatusBadRequest, form, message)
	}
	if err != nil {
		return err
	}
	redirectToList(w, r, spaceID, id)
	return nil
}

func (s *Server) createFromLine(r *http.Request, userID, spaceID string, form lineForm) (id string, err error) {
	today := planner.DateOf(s.now(r))
	line, err := form.checked(today)
	if err != nil {
		return "", err
	}
	if form.IsEvent() {
		// The server's time zone doesn't matter, as the event is written without one.
		var e calendartxt.Event
		if err := planner.SetEventText(&e, line); err != nil {
			return "", lineError(err)
		}
		err = createItem(func(id string) error {
			e.ID = id
			return s.writeItem(r, userID, spaceID, planner.KindEvents, id, "", e.Raw())
		})
		return e.ID, err
	}
	var t todotxt.Task
	if err := planner.SetTaskText(&t, line); err != nil {
		return "", lineError(err)
	}
	if t.CreatedOn.IsZero() {
		t.CreatedOn = today
	}
	err = createItem(func(id string) error {
		t.Tags["id"] = id
		return s.writeTask(r, userID, spaceID, "", t)
	})
	return t.Tags["id"], err
}

// createItem calls write with a new ID, and again with another if it's taken.
func createItem(write func(id string) error) error {
	var err error
	for range 3 {
		if err = write(planner.NewID()); !errors.Is(err, syncer.ErrConflict) {
			return err
		}
	}
	return err
}

func (s *Server) writeTask(r *http.Request, userID, spaceID, revision string, t todotxt.Task) error {
	return s.writeItem(r, userID, spaceID, planner.KindTasks, t.Tags["id"], revision, t.Raw())
}

// writeItem replaces the revision of an item, which is empty for a new one.
func (s *Server) writeItem(r *http.Request, userID, spaceID, kind, id, revision, text string) error {
	if err := checkItem(kind, id, text); err != nil {
		return err
	}
	op := syncer.Update
	if revision == "" {
		op = syncer.Create
	}
	_, err := s.write(r.Context(), userID, spaceID, kind, id, revision, &text, op)
	return err
}

// editPage shows the list with an item in the form.
func (s *Server) editPage(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		item, err := s.db.Item(r.Context(), spaceID, kind, r.PathValue("id"))
		if err != nil {
			return err
		}
		form := lineForm{Kind: kind, ID: item.ID, Replaces: r.FormValue("replaces"), Revision: item.Revision}
		if err := form.describe(item); err != nil {
			return err
		}
		form.Line = form.Original
		return s.renderList(w, r, userID, spaceID, http.StatusOK, form, "")
	}
}

// editItem changes an item, including all repeats of an event.
func (s *Server) editItem(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		form := readLineForm(r, kind)
		item, err := s.db.Item(r.Context(), spaceID, kind, form.ID)
		if err != nil {
			return err
		}
		if err := form.describe(item); err != nil {
			return err
		}
		err = syncer.ErrConflict
		if item.Revision == form.Revision {
			err = s.changeItem(r, userID, spaceID, form, item)
		}
		if errors.Is(err, syncer.ErrConflict) {
			// Keep what the user wrote, and let them decide.
			if item, err = s.db.Item(r.Context(), spaceID, kind, form.ID); err != nil {
				return err
			}
			if err := form.describe(item); err != nil {
				return err
			}
			form.Revision, form.Current = item.Revision, form.Original
			return s.renderList(w, r, userID, spaceID, http.StatusConflict, form,
				"This was changed while you were editing it. Save again to replace it with your version.")
		}
		if message, ok := formError(err); ok {
			return s.renderList(w, r, userID, spaceID, http.StatusBadRequest, form, message)
		}
		if err != nil {
			return err
		}
		redirectToList(w, r, spaceID, form.ID)
		return nil
	}
}

// changeItem replaces the line of an item with the form's.
func (s *Server) changeItem(r *http.Request, userID, spaceID string, form lineForm, item syncer.Item) error {
	line, err := form.checked(planner.DateOf(s.now(r)))
	if err != nil {
		return err
	}
	if form.Kind == planner.KindTasks {
		t := todotxt.ParseTask(item.Text)
		if err := planner.SetTaskText(&t, line); err != nil {
			return lineError(err)
		}
		return s.writeTask(r, userID, spaceID, form.Revision, t)
	}
	events, i, err := findEvent(item, form.Replaces)
	if err != nil {
		return err
	}
	if err := planner.SetEventText(&events[i], line); err != nil {
		return lineError(err)
	}
	return s.writeItem(r, userID, spaceID, form.Kind, form.ID, form.Revision, eventsText(events))
}

// findEvent returns the events of an item, which are an event and those that take
// the place of its occurrences, and the index of the one for the date replaces.
func findEvent(item syncer.Item, replaces string) (events []calendartxt.Event, i int, err error) {
	// The server's time zone doesn't matter, as they're written like they were.
	if events, err = calendartxt.Parse(strings.NewReader(item.Text), time.Local); err != nil {
		return nil, 0, err
	}
	i = slices.IndexFunc(events, func(e calendartxt.Event) bool { return planner.FormatDate(e.Replaces) == replaces })
	if i < 0 {
		return nil, 0, db.ErrNotFound
	}
	return events, i, nil
}

// eventsText is the opposite of [findEvent].
func eventsText(events []calendartxt.Event) string {
	lines := make([]string, len(events))
	for i, e := range events {
		lines[i] = e.Raw()
	}
	return strings.Join(lines, "\n")
}

// setTaskDone changes the current revision of a task, as it doesn't matter if the
// user saw an older one.
func (s *Server) setTaskDone(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	item, err := s.db.Item(r.Context(), spaceID, planner.KindTasks, r.PathValue("id"))
	if err != nil {
		return err
	}
	t := todotxt.ParseTask(item.Text)
	if planner.SetDone(&t, r.PostFormValue("done") == "true", planner.DateOf(s.now(r))) {
		if err := s.writeTask(r, userID, spaceID, item.Revision, t); err != nil {
			return err
		}
	}
	redirectToList(w, r, spaceID, "")
	return nil
}

// lineRequest asks for help with a line that's being written, and can also change
// it. Its offsets are in UTF-16, like those of scripts.
type lineRequest struct {
	Line     string  `json:"line"`
	Cursor   int     `json:"cursor"`
	Kind     string  `json:"kind"` // see lineForm
	Replaces string  `json:"replaces"`
	Set      *string `json:"set"`  // the value to give the field at the cursor
	Add      string  `json:"add"`  // the key of a field to add
	Menu     bool    `json:"menu"` // the field takes the place of the word at the cursor
}

type lineResponse struct {
	Line    string      `json:"line"`
	Cursor  int         `json:"cursor"`
	Event   bool        `json:"event"`
	Parts   []linePart  `json:"parts"`
	Fields  []lineField `json:"fields"`  // that can be added
	Summary string      `json:"summary"` // or what's wrong
	Invalid bool        `json:"invalid"`
	Empty   bool        `json:"empty"` // it's only invalid as it isn't finished
	Word    int         `json:"word"`  // where the word at the cursor starts, or -1
	Picker  *linePicker `json:"picker"`
}

type linePart struct {
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type lineField struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// linePicker is for the word at the cursor.
type linePicker struct {
	Menu     bool         `json:"menu"`  // the choices are fields to add
	Dates    bool         `json:"dates"` // choose a date, rather than one of the choices
	Required bool         `json:"required"`
	Value    string       `json:"value"`
	Start    int          `json:"start"` // of the value
	End      int          `json:"end"`
	Choices  []lineChoice `json:"choices"`
}

type lineChoice struct {
	Name  string `json:"name"`
	About string `json:"about"`
	Value string `json:"value"`
}

var lineKinds = map[planner.LineKind]string{
	planner.LineDone:      "done",
	planner.LinePriority:  "priority",
	planner.LineDate:      "date",
	planner.LineProject:   "project",
	planner.LineContext:   "context",
	planner.LineAttribute: "attribute",
	planner.LineTag:       "tag",
}

func lineFields(f planner.LineFormat) []lineField {
	fields := make([]lineField, len(f.Fields))
	for i, field := range f.Fields {
		fields[i] = lineField{field.Key, field.Name}
	}
	return fields
}

// units returns the length of a string in UTF-16.
func units(s string) int {
	n := 0
	for _, r := range s {
		n += max(1, utf16.RuneLen(r))
	}
	return n
}

// byteOffset is the opposite of [units], for the start of a string.
func byteOffset(s string, offset int) int {
	for i, r := range s {
		if offset <= 0 {
			return i
		}
		offset -= max(1, utf16.RuneLen(r))
	}
	return len(s)
}

// helpWithLine says what a line means so far and what the user can choose for the
// word at the cursor. This is what the terminal UI does while writing.
func (s *Server) helpWithLine(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	var req lineRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	today := planner.DateOf(s.now(r))
	line, cursor := req.Line, byteOffset(req.Line, req.Cursor)
	format := formatOf(req.Kind, line, req.Replaces, today)
	switch {
	case req.Set != nil:
		slot, ok := format.SlotAt(line, cursor)
		if !ok {
			return badRequest("there's nothing to choose at the cursor")
		}
		line, cursor = format.Set(line, slot, *req.Set)
	case req.Add != "":
		i := slices.IndexFunc(format.Fields, func(f planner.LineField) bool { return f.Key == req.Add })
		if i < 0 {
			return badRequest("there's no field %q", req.Add)
		}
		line, cursor = addField(format, line, cursor, format.Fields[i], req.Menu)
	}
	format = formatOf(req.Kind, line, req.Replaces, today) // it can be an event now

	res := lineResponse{
		Line:   line,
		Cursor: units(line[:cursor]),
		Event:  req.Kind == planner.KindEvents || req.Kind == "" && planner.IsEventLine(line),
		Parts:  []linePart{},
		Fields: lineFields(format),
		Word:   -1,
	}
	for _, p := range format.Parts(line) {
		if kind, ok := lineKinds[p.Kind]; ok {
			res.Parts = append(res.Parts, linePart{kind, units(line[:p.Start]), units(line[:p.End])})
		}
	}
	described := line
	if !res.Event {
		described = resolveDue(line, today)
	}
	summary, err := format.Describe(described)
	if err != nil {
		summary, res.Invalid, res.Empty = lineError(err).Error(), true, errors.Is(err, planner.ErrEmpty)
	}
	res.Summary = summary
	if start, _, ok := format.WordAt(line, cursor); ok {
		res.Word = units(line[:start])
	}
	if req.Set == nil {
		if res.Picker, err = s.pickerAt(r, spaceID, format, line, cursor, req.Add); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// addField adds a field in place of the word at the cursor, or else after it.
func addField(format planner.LineFormat, line string, cursor int, field planner.LineField, replace bool) (string, int) {
	start, end, ok := format.WordAt(line, cursor)
	switch {
	case !ok:
		start, end = cursor, cursor
	case !replace:
		start = end
	}
	if start > 0 && line[start-1] != ' ' {
		line = line[:start] + " " + line[end:]
		start++
		end = start
	}
	return format.Add(line, start, end, field)
}

// pickerAt returns what to choose for the word at the cursor, or nil. If the user
// just added a field, that's everything it can have, whatever its value is.
func (s *Server) pickerAt(r *http.Request, spaceID string, format planner.LineFormat, line string, cursor int, added string) (*linePicker, error) {
	var picker linePicker
	var all []planner.Suggestion
	start, end, ok := format.WordAt(line, cursor)
	if !ok {
		return nil, nil
	}
	if query, ok := strings.CutPrefix(line[start:end], planner.MenuPrefix); ok {
		picker.Menu = true
		all = format.Menu(query)
	} else {
		slot, ok := format.SlotAt(line, cursor)
		if !ok || added != "" && slot.Field.Key != added {
			return nil, nil
		}
		start, end = slot.ValueStart, slot.ValueEnd
		picker.Value, picker.Required = line[start:end], slot.Field.Required
		picker.Dates = slot.Field.Kind == planner.FieldDate
		var names map[string][]planner.NameCount
		if slot.Field.Kind == planner.FieldName {
			items, err := s.spaceItems(r.Context(), spaceID)
			if err != nil {
				return nil, err
			}
			events, tasks, err := parseItems(items.events, items.tasks, time.Local)
			if err != nil {
				return nil, err
			}
			names = planner.ItemNames(tasks, events)
		}
		all = slot.Field.Suggestions(names)
		if added == "" {
			all = planner.FilterSuggestions(all, picker.Value)
		}
	}
	if len(all) == 0 && !picker.Dates {
		return nil, nil
	}
	picker.Start, picker.End = units(line[:start]), units(line[:end])
	for _, c := range all {
		picker.Choices = append(picker.Choices, lineChoice{c.Name, c.About, c.Value})
	}
	return &picker, nil
}
