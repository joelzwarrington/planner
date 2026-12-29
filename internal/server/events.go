package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

// eventForm has the fields of an event, as written by the user.
type eventForm struct {
	Text     string // can have projects, contexts, tags and attributes
	Date     string
	Start    string // a time, or empty if it lasts all day
	End      string // a time
	EndDate  string // the last day, if it isn't Date
	Location string
	Every    string
	Until    string

	// These are for editing an event.
	ID       string
	Replaces string // the date of the occurrence that it takes the place of
	Revision string // that the user saw
	Current  string // the event, if someone else changed it
	TimeZone string // that it's written in, if any
	Series   bool   // it repeats
}

func readEventForm(r *http.Request) eventForm {
	value := func(name string) string { return strings.Join(strings.Fields(r.PostFormValue(name)), " ") }
	return eventForm{
		Text:     value("text"),
		Date:     value("date"),
		Start:    value("start"),
		End:      value("end"),
		EndDate:  value("enddate"),
		Location: value("location"),
		Every:    value("every"),
		Until:    value("until"),
		ID:       r.PostFormValue("id"),
		Replaces: r.PostFormValue("replaces"),
		Revision: r.PostFormValue("revision"),
	}
}

func newEventForm(e calendartxt.Event, revision string) eventForm {
	in := planner.InputOf(e)
	f := eventForm{
		Text:     in.Text,
		Location: in.Location,
		Every:    in.Every,
		Until:    in.Until,
		ID:       e.ID,
		Replaces: planner.FormatDate(e.Replaces),
		Revision: revision,
	}
	f.Date, f.Start, _ = strings.Cut(in.Start, " ")
	if strings.Contains(in.End, "-") { // it has a date
		f.EndDate, f.End, _ = strings.Cut(in.End, " ")
	} else {
		f.End = in.End
	}
	f.describe(e)
	return f
}

// describe sets what the user can't change with the form.
func (f *eventForm) describe(e calendartxt.Event) {
	f.TimeZone = e.TimeZone
	f.Series = e.Repeat != nil || len(e.Also) > 0
}

// More reports whether any of the fields that are hidden at first are used.
func (f eventForm) More() bool { return f.EndDate+f.Location+f.Every+f.Until != "" }

// Repeats returns the choices for Every, including what it is now.
func (f eventForm) Repeats() []planner.RepeatChoice {
	if slices.ContainsFunc(planner.RepeatChoices, func(c planner.RepeatChoice) bool { return c.Every == f.Every }) {
		return planner.RepeatChoices
	}
	return append(slices.Clone(planner.RepeatChoices), planner.RepeatChoice{Name: "Every " + f.Every, Every: f.Every})
}

// input returns the fields the way that planner has them.
func (f eventForm) input() (planner.EventInput, error) {
	in := planner.EventInput{
		Text:     f.Text,
		Start:    strings.TrimSpace(f.Date + " " + f.Start),
		End:      strings.TrimSpace(f.EndDate + " " + f.End),
		Location: f.Location,
		Every:    f.Every,
		Until:    f.Until,
	}
	switch {
	case f.Date == "":
		return in, &planner.FieldError{Field: "date", Err: errors.New("can't be empty")}
	case f.Start == "" && f.End != "":
		return in, &planner.FieldError{Field: "start", Err: errors.New("it needs a time if the end has one")}
	case f.Start != "" && f.End == "" && f.EndDate != "":
		return in, &planner.FieldError{Field: "end", Err: errors.New("it needs a time if the start has one")}
	}
	return in, nil
}

func (s *Server) addEvent(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	form := readEventForm(r)
	id, err := s.createEvent(r, userID, spaceID, form)
	if message, ok := formError(err); ok {
		return s.renderList(w, r, userID, spaceID, http.StatusBadRequest, addForm{Kind: planner.KindEvents, Event: form}, message)
	}
	if err != nil {
		return err
	}
	redirectToList(w, r, spaceID, id)
	return nil
}

func (s *Server) createEvent(r *http.Request, userID, spaceID string, form eventForm) (id string, err error) {
	in, err := form.input()
	if err != nil {
		return "", err
	}
	// The server's time zone doesn't matter, as the event is written without one.
	e, err := in.New()
	if err != nil {
		return "", eventError(err)
	}
	err = createItem(func(id string) error {
		e.ID = id
		return s.writeItem(r, userID, spaceID, planner.KindEvents, id, "", e.Raw())
	})
	return e.ID, err
}

// eventError makes an error with an event's fields one that [formError] can tell
// the user about.
func eventError(err error) error {
	if _, ok := errors.AsType[*planner.FieldError](err); ok {
		return err
	}
	return badRequest("%s", strings.TrimPrefix(err.Error(), "calendartxt: "))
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

func (s *Server) editEventPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	id := r.URL.Query().Get("id")
	if id == "" { // it's lost when signing in
		redirectToList(w, r, spaceID, "")
		return nil
	}
	item, err := s.db.Item(r.Context(), spaceID, planner.KindEvents, id)
	if err != nil {
		return err
	}
	events, i, err := findEvent(item, r.URL.Query().Get("replaces"))
	if err != nil {
		return err
	}
	return s.renderEvent(w, r, userID, spaceID, http.StatusOK, newEventForm(events[i], item.Revision), "")
}

func (s *Server) renderEvent(w http.ResponseWriter, r *http.Request, userID, spaceID string, status int, form eventForm, message string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	return render(w, status, "event", page{
		Title:    "Edit event",
		SignedIn: true,
		Error:    message,
		Menu:     &spaceMenu{Current: space, Spaces: spaces},
		Data: struct {
			eventForm
			Space api.Space
		}{form, space},
	})
}

// editEvent changes an event, including all of its repeats.
func (s *Server) editEvent(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	form := readEventForm(r)
	item, err := s.db.Item(r.Context(), spaceID, planner.KindEvents, form.ID)
	if err != nil {
		return err
	}
	events, i, err := findEvent(item, form.Replaces)
	if err != nil {
		return err
	}
	form.describe(events[i])
	if item.Revision == form.Revision {
		var in planner.EventInput
		if in, err = form.input(); err == nil {
			if err = planner.RewriteEvent(&events[i], in); err != nil {
				err = eventError(err)
			} else {
				err = s.writeItem(r, userID, spaceID, planner.KindEvents, form.ID, form.Revision, eventsText(events))
			}
		}
	} else {
		err = syncer.ErrConflict
	}
	if errors.Is(err, syncer.ErrConflict) {
		// Keep what the user wrote, and let them decide.
		if item, err = s.db.Item(r.Context(), spaceID, planner.KindEvents, form.ID); err != nil {
			return err
		}
		if events, i, err = findEvent(item, form.Replaces); err != nil {
			return err
		}
		form.Revision, form.Current = item.Revision, planner.EventText(events[i])
		return s.renderEvent(w, r, userID, spaceID, http.StatusConflict, form, "This event was changed while you were editing it. Save again to replace it with your version.")
	}
	if message, ok := formError(err); ok {
		return s.renderEvent(w, r, userID, spaceID, http.StatusBadRequest, form, message)
	}
	if err != nil {
		return err
	}
	redirectToList(w, r, spaceID, form.ID)
	return nil
}
