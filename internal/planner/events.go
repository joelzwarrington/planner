package planner

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
)

var (
	// ErrStartsWithTime means that a new event's text starts with a time, which
	// would be read as the event's own.
	ErrStartsWithTime = errors.New("the text can't start with a time")
	// ErrNotRepeating means that the event has to repeat for the change to apply.
	ErrNotRepeating = errors.New("the event doesn't repeat")
	// ErrNoOccurrence means that the event has no occurrence on the given date.
	ErrNoOccurrence = errors.New("the event has no occurrence on that date")
)

// EventFields are values for an event's fields, as written by the user. Those
// that are nil are left as they are, and empty ones are removed.
type EventFields struct {
	Description *string
	Start       *string // "date" or "date HH:MM"
	End         *string // like Start, or HH:MM on the start date
	Location    *string
	Notes       *string
	Projects    []string
	Contexts    []string
	Every       *string // such as day, 2weeks or mon,wed
	Until       *string // a date
}

// NewEvent returns an event with text in the calendar.txt format, but without a
// time, and with fields. Start is required, and projects and contexts are added
// to those in the text.
func NewEvent(text string, fields EventFields) (calendartxt.Event, error) {
	var start, end string
	var err error
	if fields.Start != nil {
		start = *fields.Start
	}
	if start, err = parseWhen(start); err != nil {
		return calendartxt.Event{}, &FieldError{"start", err}
	}
	if fields.End != nil {
		if end, err = parseEnd(*fields.End); err != nil {
			return calendartxt.Event{}, &FieldError{"end", err}
		}
	}
	e, err := parseEvent(start, end, text)
	if err != nil {
		return calendartxt.Event{}, err
	}
	fields.Start, fields.End = nil, nil
	err = setEventFields(&e, fields, AddNames)
	return e, err
}

// EditEvent changes the fields of an event, including all of its repeats. If
// only the start changes, the event keeps its duration, or loses its end when it
// changes between lasting all day and having a time.
//
// The event may be partly changed if there is an error.
func EditEvent(e *calendartxt.Event, fields EventFields) error {
	return setEventFields(e, fields, ReplaceNames)
}

func setEventFields(e *calendartxt.Event, fields EventFields, mergeNames func(old, given []string) []string) error {
	if fields.Start != nil || fields.End != nil {
		moved, err := reschedule(*e, fields.Start, fields.End)
		if err != nil {
			return err
		}
		*e = moved
	}
	if fields.Description != nil {
		if e.Description = strings.Join(strings.Fields(*fields.Description), " "); e.Description == "" {
			return &FieldError{"description", errEmpty}
		}
	}
	if fields.Location != nil {
		e.Location = *fields.Location
	}
	if fields.Notes != nil {
		e.Notes = *fields.Notes
	}
	if err := setNames(&e.Projects, &e.Contexts, fields.Projects, fields.Contexts, mergeNames); err != nil {
		return err
	}
	if fields.Every != nil {
		if err := setEvery(e, *fields.Every); err != nil {
			return err
		}
	}
	if fields.Until != nil {
		return setUntil(e, *fields.Until)
	}
	return nil
}

// RepeatChoice is a common rule for how often an event repeats.
type RepeatChoice struct {
	Name  string
	Every string // see [EventFields]
}

// RepeatChoices are what to offer the user, starting with not repeating.
var RepeatChoices = []RepeatChoice{
	{"Doesn't repeat", ""},
	{"Every day", "day"},
	{"Every weekday", "mon,tue,wed,thu,fri"},
	{"Every week", "week"},
	{"Every 2 weeks", "2weeks"},
	{"Every month", "month"},
	{"Every year", "year"},
}

// EventInput has the fields of an event for the user to edit as a whole.
type EventInput struct {
	Text     string // the description, projects, contexts and tags
	Start    string // see [EventFields]
	End      string
	Location string
	Every    string
	Until    string
}

// InputOf returns the fields of an event. Every has all of its rule, so it can be
// longer than what's valid for a new one.
func InputOf(e calendartxt.Event) EventInput {
	in := EventInput{Location: strings.Join(strings.Fields(e.Location), " ")}
	in.Start, in.End, _ = splitEvent(e)

	words := e
	setFields(&words, calendartxt.Event{Start: e.Start, AllDay: true})
	_, text := cutWord(words.Raw())
	in.Text = strings.Join(strings.Fields(text), " ")

	if e.Repeat != nil {
		in.Until = FormatDate(e.Repeat.Until)
		rule := *e.Repeat
		rule.Count, rule.Until = 0, time.Time{}
		raw := calendartxt.Event{Start: e.Start, AllDay: true, Description: "event", Repeat: &rule}.Raw()
		_, in.Every, _ = strings.Cut(raw, " every:")
	}
	return in
}

// New returns a new event with the fields. Its text can also have attributes.
func (in EventInput) New() (calendartxt.Event, error) {
	if strings.TrimSpace(in.Text) == "" {
		return calendartxt.Event{}, &FieldError{"text", errEmpty}
	}
	fields := EventFields{Start: &in.Start, End: &in.End}
	for value, field := range map[*string]**string{
		&in.Location: &fields.Location,
		&in.Every:    &fields.Every,
		&in.Until:    &fields.Until,
	} {
		if *value != "" {
			*field = value
		}
	}
	return NewEvent(in.Text, fields)
}

// RewriteEvent changes the fields of an event that aren't the same as in [InputOf],
// including for all of its repeats. Unlike [EditEvent], the end is only what it
// says. The event is unchanged if there is an error.
func RewriteEvent(e *calendartxt.Event, in EventInput) error {
	old, edited := InputOf(*e), *e
	if e.Repeat != nil {
		rule := *e.Repeat
		edited.Repeat = &rule
	}
	if text := strings.Join(strings.Fields(in.Text), " "); text != old.Text {
		if err := rewriteText(&edited, text); err != nil {
			return &FieldError{"text", err}
		}
	}
	var fields EventFields
	if in.Start != old.Start || in.End != old.End {
		fields.Start, fields.End = &in.Start, &in.End
	}
	if in.Location != old.Location {
		fields.Location = &in.Location
	}
	if in.Every != old.Every {
		fields.Every = &in.Every
	}
	if in.Until != old.Until {
		fields.Until = &in.Until
	}
	if err := EditEvent(&edited, fields); err != nil {
		return err
	}
	*e = edited
	return nil
}

// SetEventText replaces all of an event with text like that of [EventText], except
// for its ID. Which occurrence it replaces can't change, as that belongs to another
// event. The event is unchanged if there is an error.
func SetEventText(e *calendartxt.Event, text string) error {
	if text = oneLine(text); text == "" {
		return errEmpty
	}
	parsed, err := calendartxt.ParseEvent(text, time.Local)
	if err != nil {
		return err
	}
	if !parsed.Replaces.Equal(e.Replaces) {
		return errors.New("can't change replaces:")
	}
	parsed.ID = e.ID
	*e = parsed
	return nil
}

// rewriteText replaces the description, projects, contexts and tags of an event.
func rewriteText(e *calendartxt.Event, text string) error {
	if text == "" {
		return errEmpty
	}
	const date = "2000-01-01"
	words, err := parseEvent(date, "", text)
	if err != nil {
		return err
	}
	plain := words
	setFields(&plain, calendartxt.Event{Start: words.Start, AllDay: true})
	if plain.Raw() != words.Raw() {
		return errors.New("can't have attributes, such as loc: or url:")
	}
	setFields(&words, *e)
	*e = words
	return nil
}

// MoveEnd returns the end that keeps an event's duration when its start changes.
// It reports false if any of them are invalid.
func MoveEnd(start, end, newStart string) (string, bool) {
	in := EventInput{Text: "event", Start: start, End: end}
	e, err := in.New()
	if err != nil {
		return "", false
	}
	if e, err = reschedule(e, &newStart, nil); err != nil {
		return "", false
	}
	return InputOf(e).End, true
}

// Occurrences returns the occurrences of events from the first date to the last,
// inclusive, in local time.
func Occurrences(events []calendartxt.Event, first, last time.Time) []calendartxt.Occurrence {
	return calendartxt.Between(events, midnight(first), midnight(last.AddDate(0, 0, 1)))
}

// WithReplacements returns the indexes of events along with those of the events
// that replace one of their occurrences, in order. Without the event they belong
// to, these would be left behind as events of their own.
func WithReplacements(events []calendartxt.Event, indexes []int) []int {
	all := slices.Clone(indexes)
	for _, i := range indexes {
		if events[i].ID == "" || !events[i].Replaces.IsZero() {
			continue
		}
		for j, e := range events {
			if e.ID == events[i].ID && !e.Replaces.IsZero() {
				all = append(all, j)
			}
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// FilterEvents returns the events that have any of the projects and any of the
// contexts, either of which may be empty to match all events. If part of a
// series matches, whether that's the repeating event or one that replaces an
// occurrence, all of it is included.
func FilterEvents(events []calendartxt.Event, projects, contexts []string) []calendartxt.Event {
	matches := func(e calendartxt.Event) bool {
		return MatchesAny(e.Projects, projects) && MatchesAny(e.Contexts, contexts)
	}
	series := make(map[string]bool) // IDs with a match
	for _, e := range events {
		if e.ID != "" && matches(e) {
			series[e.ID] = true
		}
	}
	var found []calendartxt.Event
	for _, e := range events {
		if series[e.ID] || matches(e) {
			found = append(found, e)
		}
	}
	return found
}

// SkipOccurrence makes the repeating event at index i skip its occurrence on a
// date in local time.
func SkipOccurrence(events []calendartxt.Event, i int, date time.Time) error {
	e := &events[i]
	if e.Repeat == nil && len(e.Also) == 0 {
		return ErrNotRepeating
	}
	found := false
	for _, o := range Occurrences(events, date, date) {
		if o.Index == i && !o.Start.Before(midnight(date)) {
			// Except has dates in the event's own time zone.
			e.Except = append(e.Except, DateOf(o.Start))
			found = true
		}
	}
	if !found {
		return ErrNoOccurrence
	}
	return nil
}

// FormatWhen formats an occurrence's date and time of day, in local time.
func FormatWhen(e calendartxt.Event) (date, clock string) {
	const day = "Mon 2006-01-02"
	if e.AllDay {
		date = e.Start.Format(day)
		if !e.End.IsZero() && !e.End.Equal(e.Start) {
			date += " to " + e.End.Format(day)
		}
		return date, "all day"
	}
	start := e.Start.Local()
	date, clock = start.Format(day), start.Format("15:04")
	if !e.End.IsZero() {
		end := e.End.Local()
		clock += "-" + end.Format("15:04")
		if days := DaysBetween(start, end); days > 0 {
			clock += fmt.Sprintf(" (+%dd)", days)
		}
	}
	return date, clock
}

// EventSummary describes an event on one line, without its less common attributes.
func EventSummary(e calendartxt.Event) string {
	words := []string{e.Summary()}
	if e.Location != "" {
		words = append(words, "("+strings.Join(strings.Fields(e.Location), " ")+")")
	}
	if e.Status == calendartxt.Tentative || e.Status == calendartxt.Cancelled {
		words = append(words, "["+string(e.Status)+"]")
	}
	return strings.Join(words, " ")
}

// setEvery replaces the rule that e repeats by, but keeps when it ends.
func setEvery(e *calendartxt.Event, every string) error {
	if every == "" {
		e.Repeat = nil
		return nil
	}
	if strings.ContainsAny(every, " \t\n\"") {
		return &FieldError{"every", fmt.Errorf("invalid rule %q, want one like week, 2weeks or mon,wed", every)}
	}
	parsed, err := calendartxt.ParseEvent("2000-01-01 event every:"+every, time.Local)
	if err != nil {
		return &FieldError{"every", err}
	}
	if e.Repeat != nil {
		parsed.Repeat.Count, parsed.Repeat.Until = e.Repeat.Count, e.Repeat.Until
	}
	e.Repeat = parsed.Repeat
	return nil
}

func setUntil(e *calendartxt.Event, until string) error {
	if e.Repeat == nil {
		if until == "" {
			return nil
		}
		return &FieldError{"until", ErrNotRepeating}
	}
	e.Repeat.Count, e.Repeat.Until = 0, time.Time{}
	if until == "" {
		return nil
	}
	date, err := ParseDate(until)
	if err != nil {
		return &FieldError{"until", err}
	}
	if date.Before(DateOf(e.Start)) {
		return &FieldError{"until", errors.New("can't be before the event starts")}
	}
	e.Repeat.Until = date
	return nil
}

// midnight returns the start of a date in local time.
func midnight(date time.Time) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// DaysBetween returns the number of days from the date of a to that of b.
func DaysBetween(a, b time.Time) int {
	return int(DateOf(b).Sub(DateOf(a)) / (24 * time.Hour))
}
