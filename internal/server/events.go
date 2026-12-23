package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"joelw.dev/planner/internal/planner"
)

// eventForm has the fields of a new event, as written by the user.
type eventForm struct {
	Text     string // can have projects, contexts, tags and attributes
	Date     string
	Start    string // a time, or empty if it lasts all day
	End      string // a time
	EndDate  string // the last day, if it isn't Date
	Location string
	Every    string
	Until    string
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
	}
}

// More reports whether any of the fields that are hidden at first are used.
func (f eventForm) More() bool { return f.EndDate+f.Location+f.Every+f.Until != "" }

// Repeats returns the choices for Every.
func (f eventForm) Repeats() []planner.RepeatChoice { return planner.RepeatChoices }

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
		return s.renderItems(w, r, userID, spaceID, planner.KindEvents, http.StatusBadRequest, form, message)
	}
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/spaces/"+url.PathEscape(spaceID)+"/events?"+url.Values{"added": {id}}.Encode(), http.StatusSeeOther)
	return nil
}

func (s *Server) createEvent(r *http.Request, userID, spaceID string, form eventForm) (id string, err error) {
	in, err := form.input()
	if err != nil {
		return "", err
	}
	// The server's time zone doesn't matter, as the event is written without one.
	e, err := in.New()
	if _, ok := errors.AsType[*planner.FieldError](err); ok {
		return "", err
	}
	if err != nil {
		return "", badRequest("%s", strings.TrimPrefix(err.Error(), "calendartxt: "))
	}
	err = createItem(func(id string) error {
		e.ID = id
		return s.writeItem(r, userID, spaceID, planner.KindEvents, id, "", e.Raw())
	})
	return e.ID, err
}
