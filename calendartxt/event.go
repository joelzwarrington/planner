// Package calendartxt reads and writes calendar events as plain text, one event
// per line. It is a companion to the todo.txt format, and can represent most of
// what an iCalendar (.ics) event can, which it also converts to and from.
//
// See README.md for a description of the format.
package calendartxt

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Event is a single line of a calendar file.
//
// The format is precise to the second. Fields documented as dates only use the
// calendar date of their value; parsed dates are midnight UTC.
type Event struct {
	Start  time.Time
	End    time.Time // zero if none; the last day, inclusive, if AllDay
	AllDay bool

	// TimeZone is the IANA name of the zone that Start is written in, such as
	// "America/Toronto". If it's empty the event is in local time.
	TimeZone    string
	EndTimeZone string // zone End is written in, if not TimeZone

	Repeat *Repeat     // nil if the event doesn't follow a rule
	Also   []time.Time // starts of extra occurrences; dates if AllDay
	Except []time.Time // dates of occurrences to skip

	// ID identifies the event, and is shared with any events that replace one
	// of its occurrences. Replaces is the date of the replaced occurrence.
	ID       string
	Replaces time.Time

	Description string   // excludes everything held by another field
	Projects    []string // without the leading "+"
	Contexts    []string // without the leading "@"

	Location    string // a physical place, such as an address
	Geo         *Geo
	URL         string
	Notes       string // may span several lines
	Attachments []string

	Organizer Person
	Attendees []Attendee

	Status     Status
	Visibility Visibility
	Free       bool            // the event doesn't make you busy
	Priority   int             // 1 (highest) to 9, or 0 if none
	Reminders  []time.Duration // how long before Start

	Tags map[string]string // any other key:value pairs

	// raw is the line the event was parsed from and loc the location used for
	// local times. They let Raw keep the original wording of unchanged parts.
	raw string
	loc *time.Location
}

// Geo is a position in decimal degrees.
type Geo struct {
	Latitude, Longitude float64
}

// Person is someone involved in an event. Either field may be empty.
type Person struct {
	Name, Email string
}

// Attendee is a person invited to an event.
type Attendee struct {
	Person
	Response Response
	Role     Role
}

// Status says whether an event is going ahead. It's empty if not specified.
type Status string

const (
	Tentative Status = "tentative"
	Confirmed Status = "confirmed"
	Cancelled Status = "cancelled"
)

// Visibility says who may see an event's details. It's empty if not specified.
type Visibility string

const (
	Public       Visibility = "public"
	Private      Visibility = "private"
	Confidential Visibility = "confidential"
)

// Response is an attendee's answer to an invitation. It's empty if they
// haven't answered.
type Response string

const (
	Accepted  Response = "accepted"
	Declined  Response = "declined"
	Maybe     Response = "maybe"
	Delegated Response = "delegated"
)

// Role is an attendee's part in an event. It's empty for a required attendee.
type Role string

const (
	Chair    Role = "chair"
	Optional Role = "optional"
	Informed Role = "informed" // not expected to attend
)

// ParseEvent parses a single line. Events without a time zone are in loc.
func ParseEvent(line string, loc *time.Location) (Event, error) {
	e, _, err := parseLine(line, loc)
	if err != nil {
		return Event{}, fmt.Errorf("calendartxt: %w", err)
	}
	return e, nil
}

// Parse reads events from r, one per line, skipping blank lines. Events without
// a time zone are in loc. It stops at the first invalid line, which the error
// identifies by number.
func Parse(r io.Reader, loc *time.Location) ([]Event, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var events []Event
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		if strings.TrimSpace(line) == "" {
			continue
		}
		e, _, err := parseLine(line, loc)
		if err != nil {
			return nil, fmt.Errorf("calendartxt: line %d: %w", n, err)
		}
		events = append(events, e)
	}
	return events, nil
}

// Raw formats the event as a line of a calendar file, without a newline.
//
// A parsed event keeps its original wording. If its projects, contexts,
// attributes or tags have changed, only those words are replaced or removed, and
// new ones are added at the end. A changed description is written first.
//
// Raw doesn't validate the event; Write does.
func (e Event) Raw() string {
	when, text := e.formatWhen(), " "+e.formatText()
	if e.raw != "" {
		if orig, origText, err := parseLine(e.raw, e.loc); err == nil {
			if when == orig.formatWhen() {
				when = strings.TrimSuffix(e.raw, origText)
			}
			if text == " "+orig.formatText() {
				text = origText
			} else if edited, ok := e.editText(orig, origText); ok {
				text = " " + edited
			}
		}
	}
	return when + text
}

// Summary returns the event's description, projects and contexts on one line. A
// parsed event keeps their original wording if they are unchanged.
func (e Event) Summary() string {
	if e.raw != "" {
		orig, text, err := parseLine(e.raw, e.loc)
		if err == nil && e.Description == orig.Description &&
			slices.Equal(e.Projects, orig.Projects) &&
			slices.Equal(e.Contexts, orig.Contexts) {
			tokens, _ := scan(text) // parseLine has checked it
			var words []string
			for _, tok := range tokens {
				if tok.key == "" {
					words = append(words, tok.value)
				}
			}
			return strings.Join(words, " ")
		}
	}
	return Event{Description: e.Description, Projects: e.Projects, Contexts: e.Contexts}.formatText()
}

// Write writes events to w, one per line. If any event can't be represented in
// the format, it returns an error without writing anything.
func Write(w io.Writer, events []Event) error {
	var b strings.Builder
	for i, e := range events {
		if err := e.validate(); err != nil {
			return fmt.Errorf("calendartxt: event %d: %w", i+1, err)
		}
		b.WriteString(e.Raw())
		b.WriteByte('\n')
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// attributes are the keys with a meaning in the format, and whether each may
// appear more than once. Any other key is a tag.
var attributes = map[string]bool{
	"tz": false, "endtz": false,
	"every": false, "on": false, "monthday": false, "yearday": false,
	"month": false, "pos": false, "weekstart": false,
	"count": false, "until": false, "also": true, "except": true,
	"id": false, "replaces": false,
	"loc": false, "geo": false, "url": false, "notes": false, "attach": true,
	"organizer": false, "with": true,
	"status": false, "visibility": false, "show": false, "pri": false,
	"remind": true,
}

// parseLine parses a line, also returning everything after its time.
func parseLine(line string, loc *time.Location) (e Event, text string, err error) {
	line = strings.ReplaceAll(strings.TrimSpace(line), "\n", " ")
	w, text, err := parseWhen(line)
	if err != nil {
		return Event{}, "", err
	}
	if strings.TrimSpace(text) == "" {
		return Event{}, "", errors.New("event has no text")
	}

	e = Event{raw: line, loc: loc, Tags: make(map[string]string)}
	tokens, err := scan(text)
	if err != nil {
		return Event{}, "", err
	}
	var words []string
	attrs := make(map[string][]string)
	for _, tok := range tokens {
		if repeatable, ok := attributes[tok.key]; ok {
			if len(attrs[tok.key]) > 0 && !repeatable {
				return Event{}, "", fmt.Errorf("%s: is repeated", tok.key)
			}
			attrs[tok.key] = append(attrs[tok.key], tok.value)
		} else if tok.key != "" {
			if _, exists := e.Tags[tok.key]; !exists {
				e.Tags[tok.key] = tok.value
			}
		} else if name, ok := strings.CutPrefix(tok.value, "+"); ok && name != "" {
			e.Projects = append(e.Projects, name)
		} else if name, ok := strings.CutPrefix(tok.value, "@"); ok && name != "" {
			e.Contexts = append(e.Contexts, name)
		} else {
			words = append(words, tok.value)
		}
	}
	e.Description = strings.Join(words, " ")

	if err := e.setTimes(w, attrs); err != nil {
		return Event{}, "", err
	}
	if err := e.setRepeat(attrs); err != nil {
		return Event{}, "", err
	}
	if err := e.setDetails(attrs); err != nil {
		return Event{}, "", err
	}
	return e, text, nil
}

// when is the time at the start of a line, before its zone is known.
type when struct {
	startDate, endDate   time.Time // endDate is zero if not written
	startClock, endClock string    // empty if not written
}

// parseWhen parses the time at the start of line, in one of these forms:
//
//	DATE
//	DATE..DATE
//	DATE TIME
//	DATE TIME-TIME
//	DATE TIME..DATE TIME
func parseWhen(line string) (w when, text string, err error) {
	field, text := cutWord(line)
	start, end, isRange := strings.Cut(field, "..")
	if w.startDate, err = parseDate(start); err != nil {
		return w, "", err
	}
	if isRange {
		w.endDate, err = parseDate(end)
		return w, text, err
	}

	field, rest := cutWord(strings.TrimLeftFunc(text, unicode.IsSpace))
	if !looksLikeTime(field) {
		return w, text, nil
	}
	if start, end, ok := strings.Cut(field, ".."); ok {
		w.startClock = start
		if w.endDate, err = parseDate(end); err != nil {
			return w, "", err
		}
		w.endClock, rest = cutWord(strings.TrimLeftFunc(rest, unicode.IsSpace))
		if w.endClock == "" {
			return w, "", errors.New("missing end time")
		}
	} else {
		w.startClock, w.endClock, ok = strings.Cut(field, "-")
		if ok && w.endClock == "" {
			return w, "", fmt.Errorf("invalid time %q", field)
		}
	}
	return w, rest, nil
}

// looksLikeTime reports whether word starts with digits and a colon, so that a
// mistake such as 9:00 is reported instead of being taken as text.
func looksLikeTime(word string) bool {
	digits, _, ok := strings.Cut(word, ":")
	if !ok || digits == "" {
		return false
	}
	return strings.Trim(digits, "0123456789") == ""
}

func (e *Event) setTimes(w when, attrs map[string][]string) error {
	e.TimeZone, e.EndTimeZone = first(attrs["tz"]), first(attrs["endtz"])
	if w.startClock == "" {
		if e.TimeZone != "" || e.EndTimeZone != "" {
			return errors.New("an all-day event can't have a time zone")
		}
		e.AllDay = true
		e.Start = onDate(w.startDate, time.Time{}, e.loc)
		if !w.endDate.IsZero() {
			if w.endDate.Before(w.startDate) {
				return errors.New("event ends before it starts")
			}
			e.End = onDate(w.endDate, time.Time{}, e.loc)
		}
		return nil
	}

	startLoc, err := loadZone(e.TimeZone, e.loc)
	if err != nil {
		return err
	}
	startClock, err := parseClock(w.startClock)
	if err != nil {
		return err
	}
	e.Start = onDate(w.startDate, startClock, startLoc)

	if w.endClock == "" {
		if e.EndTimeZone != "" {
			return errors.New("endtz: needs an end time")
		}
		return nil
	}
	endLoc, err := loadZone(e.EndTimeZone, startLoc)
	if err != nil {
		return err
	}
	endClock, err := parseClock(w.endClock)
	if err != nil {
		return err
	}
	if w.endDate.IsZero() {
		e.End = nextClock(e.Start, w.startDate, endClock, endLoc)
		return nil
	}
	e.End = onDate(w.endDate, endClock, endLoc)
	if e.End.Before(e.Start) {
		return errors.New("event ends before it starts")
	}
	return nil
}

// nextClock returns the time of clock on date, or on the following day if that
// would be before start.
func nextClock(start, date, clock time.Time, loc *time.Location) time.Time {
	end := onDate(date, clock, loc)
	if end.Before(start) {
		end = onDate(date.AddDate(0, 0, 1), clock, loc)
	}
	return end
}

func (e *Event) setRepeat(attrs map[string][]string) (err error) {
	e.Repeat, err = parseRepeat(attrs)
	if err != nil {
		return err
	}
	for _, value := range attrs["also"] {
		for item := range strings.SplitSeq(value, ",") {
			day, clock, hasClock := strings.Cut(item, "T")
			date, err := parseDate(day)
			if err != nil {
				return fmt.Errorf("also: %w", err)
			}
			at := e.Start
			if hasClock {
				if e.AllDay {
					return errors.New("also: an all-day event can't have a time")
				}
				if at, err = parseClock(clock); err != nil {
					return fmt.Errorf("also: %w", err)
				}
			}
			e.Also = append(e.Also, onDate(date, at, e.Start.Location()))
		}
	}
	for _, value := range attrs["except"] {
		for item := range strings.SplitSeq(value, ",") {
			date, err := parseDate(item)
			if err != nil {
				return fmt.Errorf("except: %w", err)
			}
			e.Except = append(e.Except, date)
		}
	}

	e.ID = first(attrs["id"])
	if value := first(attrs["replaces"]); value != "" {
		if e.Replaces, err = parseDate(value); err != nil {
			return fmt.Errorf("replaces: %w", err)
		}
		if e.ID == "" {
			return errors.New("replaces: needs an id:")
		}
		if e.Repeat != nil || e.Also != nil {
			return errors.New("replaces: can't be used on a repeating event")
		}
	}
	return nil
}

func (e *Event) setDetails(attrs map[string][]string) (err error) {
	e.Location = first(attrs["loc"])
	e.URL = first(attrs["url"])
	e.Notes = first(attrs["notes"])
	e.Attachments = attrs["attach"]

	if value := first(attrs["geo"]); value != "" {
		if e.Geo, err = parseGeo(value); err != nil {
			return err
		}
	}
	if value := first(attrs["organizer"]); value != "" {
		e.Organizer = parsePerson(value)
	}
	for _, value := range attrs["with"] {
		a, err := parseAttendee(value)
		if err != nil {
			return err
		}
		e.Attendees = append(e.Attendees, a)
	}

	e.Status = Status(first(attrs["status"]))
	switch e.Status {
	case "", Tentative, Confirmed, Cancelled:
	default:
		return fmt.Errorf("invalid status %q", e.Status)
	}
	e.Visibility = Visibility(first(attrs["visibility"]))
	switch e.Visibility {
	case "", Public, Private, Confidential:
	default:
		return fmt.Errorf("invalid visibility %q", e.Visibility)
	}
	switch value := first(attrs["show"]); value {
	case "", "busy":
	case "free":
		e.Free = true
	default:
		return fmt.Errorf("show: must be busy or free, not %q", value)
	}
	if value := first(attrs["pri"]); value != "" {
		if e.Priority, err = parseInt(value, 1, 9); err != nil {
			return fmt.Errorf("pri: %w", err)
		}
	}
	for _, value := range attrs["remind"] {
		for item := range strings.SplitSeq(value, ",") {
			d, err := parseDuration(item)
			if err != nil {
				return fmt.Errorf("remind: %w", err)
			}
			e.Reminders = append(e.Reminders, d)
		}
	}
	return nil
}

// token is a word of an event's text. Its key is empty unless it's key:value.
type token struct {
	key, value string
	raw        string // as it was written
}

func scan(text string) ([]token, error) {
	var tokens []token
	for {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			return tokens, nil
		}
		tok, rest, err := scanToken(text)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
		text = rest
	}
}

// scanToken returns the token at the start of text, which must start with a word,
// and what comes after it. If its quoted value is invalid, the token has
// everything after the key along with the error.
func scanToken(text string) (tok token, rest string, err error) {
	word, rest := cutWord(text)
	tok = token{value: word}
	if key, value, ok := strings.Cut(word, ":"); ok && startsWithLetter(key) {
		_, known := attributes[key]
		if strings.HasPrefix(value, `"`) {
			quoted, after, ok := unquote(text[len(key)+1:])
			if ok {
				tok.key, tok.value, rest = key, quoted, after
			} else if known {
				return token{key: key, value: text[len(key)+1:]}, "", fmt.Errorf("%s: has an invalid quoted value", key)
			}
		} else if value != "" && (known || plainTagValue(value)) {
			tok.key, tok.value = key, value
		}
	}
	tok.raw = text[:len(text)-len(rest)]
	return tok, rest, nil
}

// plainTagValue reports whether a tag's value can be written without quotes.
// URLs and words with several colons are left as text.
func plainTagValue(value string) bool {
	return !strings.Contains(value, ":") && !strings.HasPrefix(value, "//")
}

// unquote parses the quoted string at the start of s, which must be non-empty
// and be followed by a space or the end of s.
func unquote(s string) (value, rest string, ok bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '"':
			rest = s[i+1:]
			r, _ := utf8.DecodeRuneInString(rest)
			return b.String(), rest, b.Len() > 0 && (rest == "" || unicode.IsSpace(r))
		case s[i] == '\\' && i+1 < len(s) && strings.IndexByte(`"\n`, s[i+1]) >= 0:
			i++
			if s[i] == 'n' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return "", "", false
}

func cutWord(s string) (word, rest string) {
	if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

func startsWithLetter(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func parseDate(s string) (time.Time, error) {
	date, err := time.Parse(time.DateOnly, s)
	if err != nil || date.Year() < 1000 {
		return time.Time{}, fmt.Errorf("invalid date %q, want YYYY-MM-DD", s)
	}
	return date, nil
}

func parseClock(s string) (time.Time, error) {
	layout := "15:04"
	if len(s) == len(time.TimeOnly) {
		layout = time.TimeOnly
	}
	// time.Parse would accept an hour of one digit.
	clock, err := time.Parse(layout, s)
	if err != nil || len(s) != len(layout) {
		return time.Time{}, fmt.Errorf("invalid time %q, want HH:MM", s)
	}
	return clock, nil
}

// onDate combines the calendar date of date with the clock reading of clock.
func onDate(date, clock time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, clock.Hour(), clock.Minute(), clock.Second(), 0, loc)
}

// loadZone returns the named zone, or fallback if name is empty.
func loadZone(name string, fallback *time.Location) (*time.Location, error) {
	if name == "" {
		return fallback, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, fmt.Errorf("unknown time zone %q", name)
	}
	return loc, nil
}

func parseInt(s string, low, high int) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%q is not a number from %d to %d", s, low, high)
	}
	return n, nil
}

func parseGeo(s string) (*Geo, error) {
	lat, lon, _ := strings.Cut(s, ",")
	latitude, err1 := strconv.ParseFloat(lat, 64)
	longitude, err2 := strconv.ParseFloat(lon, 64)
	if err1 != nil || err2 != nil || !(math.Abs(latitude) <= 90) || !(math.Abs(longitude) <= 180) {
		return nil, fmt.Errorf("invalid geo %q, want LATITUDE,LONGITUDE", s)
	}
	return &Geo{latitude, longitude}, nil
}

// parsePerson parses "Name <email>", "email" or "Name".
func parsePerson(s string) Person {
	s = strings.TrimSpace(s)
	if name, email, ok := strings.Cut(strings.TrimSuffix(s, ">"), "<"); ok && strings.HasSuffix(s, ">") {
		return Person{Name: strings.TrimSpace(name), Email: strings.TrimSpace(email)}
	}
	if strings.Contains(s, "@") && !strings.ContainsFunc(s, unicode.IsSpace) {
		return Person{Email: s}
	}
	return Person{Name: s}
}

// parseAttendee parses a person followed by any of ";response" and ";role".
func parseAttendee(s string) (Attendee, error) {
	person, rest, more := strings.Cut(s, ";")
	a := Attendee{Person: parsePerson(person)}
	if a.Person == (Person{}) {
		return a, fmt.Errorf("with: %q has no name or email", s)
	}
	for more {
		var word string
		word, rest, more = strings.Cut(rest, ";")
		switch {
		case a.Response == "" && isResponse(Response(word)):
			a.Response = Response(word)
		case a.Role == "" && isRole(Role(word)):
			a.Role = Role(word)
		default:
			return a, fmt.Errorf("with: invalid response or role %q", word)
		}
	}
	return a, nil
}

func isResponse(r Response) bool {
	return r == Accepted || r == Declined || r == Maybe || r == Delegated
}

func isRole(r Role) bool {
	return r == Chair || r == Optional || r == Informed
}

// durationUnits are in decreasing order of length.
var durationUnits = []struct {
	suffix byte
	length time.Duration
}{
	{'w', 7 * 24 * time.Hour},
	{'d', 24 * time.Hour},
	{'h', time.Hour},
	{'m', time.Minute},
	{'s', time.Second},
}

// parseDuration parses a duration such as 15m, 1h30m or 2d. A leading minus
// sign makes it negative.
func parseDuration(s string) (time.Duration, error) {
	invalid := fmt.Errorf("invalid duration %q, want one like 15m, 2h or 1d", s)
	rest, negative := strings.CutPrefix(s, "-")
	if rest == "" {
		return 0, invalid
	}
	var total time.Duration
	for rest != "" {
		i := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
		if i < 1 {
			return 0, invalid
		}
		n, err := strconv.ParseInt(rest[:i], 10, 64)
		if err != nil {
			return 0, invalid
		}
		var length time.Duration
		for _, unit := range durationUnits {
			if unit.suffix == rest[i] {
				length = unit.length
			}
		}
		if length == 0 || time.Duration(n) > (math.MaxInt64-total)/length {
			return 0, invalid
		}
		total += time.Duration(n) * length
		rest = rest[i+1:]
	}
	if negative {
		total = -total
	}
	return total, nil
}

// local returns the location that times without a zone are written in.
func (e Event) local() *time.Location {
	if e.loc != nil {
		return e.loc
	}
	return e.Start.Location()
}

// zones returns the locations that Start and End are written in. Unknown zones
// are ignored here and reported by validate.
func (e Event) zones() (start, end *time.Location) {
	start, err := loadZone(e.TimeZone, e.local())
	if err != nil {
		start = e.local()
	}
	end, err = loadZone(e.EndTimeZone, start)
	if err != nil {
		end = start
	}
	return start, end
}

func (e Event) formatWhen() string {
	if e.AllDay {
		s := formatDate(e.Start)
		if !e.End.IsZero() {
			s += ".." + formatDate(e.End)
		}
		return s
	}

	startLoc, endLoc := e.zones()
	start := e.Start.In(startLoc)
	s := formatDate(start) + " " + formatClock(start)
	if e.End.IsZero() {
		return s
	}
	end := e.End.In(endLoc).Truncate(time.Second)
	if nextClock(start.Truncate(time.Second), start, end, endLoc).Equal(end) {
		return s + "-" + formatClock(end)
	}
	return s + ".." + formatDate(end) + " " + formatClock(end)
}

// formatText formats everything after the time.
func (e Event) formatText() string {
	words := strings.Fields(e.Description)
	attr := func(key, value string) {
		if value != "" {
			words = append(words, formatAttribute(key, value))
		}
	}

	for _, name := range e.Projects {
		words = append(words, "+"+name)
	}
	for _, name := range e.Contexts {
		words = append(words, "@"+name)
	}
	attr("loc", e.Location)
	if e.Geo != nil {
		attr("geo", formatFloat(e.Geo.Latitude)+","+formatFloat(e.Geo.Longitude))
	}
	attr("url", e.URL)
	if e.Repeat != nil {
		e.Repeat.format(attr)
	}
	attr("also", joinFunc(e.Also, e.formatAlso))
	attr("except", joinFunc(e.Except, formatDate))
	attr("tz", e.TimeZone)
	attr("endtz", e.EndTimeZone)
	attr("status", string(e.Status))
	attr("visibility", string(e.Visibility))
	if e.Free {
		attr("show", "free")
	}
	if e.Priority != 0 {
		attr("pri", strconv.Itoa(e.Priority))
	}
	attr("remind", joinFunc(e.Reminders, formatDuration))
	attr("organizer", e.Organizer.format())
	for _, a := range e.Attendees {
		value := a.Person.format()
		if a.Response != "" {
			value += ";" + string(a.Response)
		}
		if a.Role != "" {
			value += ";" + string(a.Role)
		}
		attr("with", value)
	}
	for _, value := range e.Attachments {
		attr("attach", value)
	}
	attr("notes", e.Notes)
	attr("id", e.ID)
	if !e.Replaces.IsZero() {
		attr("replaces", formatDate(e.Replaces))
	}
	for _, key := range slices.Sorted(maps.Keys(e.Tags)) {
		attr(key, e.Tags[key])
	}
	return strings.Join(words, " ")
}

// formatAlso leaves out the time if it's the same as the event's.
// editText applies the differences between orig and e to text, which orig was
// parsed from, leaving its other words where they are. It reports false if the
// result wouldn't be read back as e.
func (e Event) editText(orig Event, text string) (edited string, ok bool) {
	tokens, err1 := scan(text)
	oldTokens, err2 := scan(orig.formatText())
	newTokens, err3 := scan(e.formatText())
	if err1 != nil || err2 != nil || err3 != nil {
		return "", false
	}
	before, after := wordsByKey(oldTokens), wordsByKey(newTokens)

	var words []string
	newDescription := e.Description != orig.Description
	if newDescription {
		words = strings.Fields(e.Description)
	}
	projects, contexts := e.Projects, e.Contexts
	written := make(map[string]bool) // changed keys
	for _, tok := range tokens {
		if tok.key != "" {
			if !slices.Equal(before[tok.key], after[tok.key]) {
				if !written[tok.key] {
					words = append(words, after[tok.key]...)
					written[tok.key] = true
				}
				continue
			}
		} else if name, ok := strings.CutPrefix(tok.value, "+"); ok && name != "" {
			if len(projects) == 0 || projects[0] != name {
				continue
			}
			projects = projects[1:]
		} else if name, ok := strings.CutPrefix(tok.value, "@"); ok && name != "" {
			if len(contexts) == 0 || contexts[0] != name {
				continue
			}
			contexts = contexts[1:]
		} else if newDescription {
			continue
		}
		words = append(words, tok.raw)
	}
	for _, name := range projects {
		words = append(words, "+"+name)
	}
	for _, name := range contexts {
		words = append(words, "@"+name)
	}
	for _, tok := range newTokens {
		if tok.key != "" && !written[tok.key] && !slices.Equal(before[tok.key], after[tok.key]) {
			words = append(words, after[tok.key]...)
			written[tok.key] = true
		}
	}

	edited = strings.Join(words, " ")
	got, _, err := parseLine(e.formatWhen()+" "+edited, e.local())
	return edited, err == nil && got.formatText() == e.formatText()
}

// wordsByKey groups the words of the tokens that have a key.
func wordsByKey(tokens []token) map[string][]string {
	words := make(map[string][]string)
	for _, tok := range tokens {
		if tok.key != "" {
			words[tok.key] = append(words[tok.key], tok.raw)
		}
	}
	return words
}

func (e Event) formatAlso(t time.Time) string {
	if e.AllDay {
		return formatDate(t)
	}
	loc, _ := e.zones()
	t = t.In(loc)
	if formatClock(t) == formatClock(e.Start.In(loc)) {
		return formatDate(t)
	}
	return formatDate(t) + "T" + formatClock(t)
}

func (e Event) validate() error {
	if e.Start.IsZero() {
		return errors.New("event has no start")
	}
	for _, name := range e.Projects {
		if !validName(name) {
			return fmt.Errorf("invalid project %q", name)
		}
	}
	for _, name := range e.Contexts {
		if !validName(name) {
			return fmt.Errorf("invalid context %q", name)
		}
	}
	for key, value := range e.Tags {
		if _, known := attributes[key]; known {
			return fmt.Errorf("tag %q has a field of its own", key)
		}
		if !validName(key) || !startsWithLetter(key) || strings.Contains(key, ":") || value == "" {
			return fmt.Errorf("invalid tag %q", key+":"+value)
		}
	}
	if slices.Contains(e.Attachments, "") {
		return errors.New("empty attachment")
	}
	for _, a := range e.Attendees {
		if a.Person == (Person{}) {
			return errors.New("attendee has no name or email")
		}
	}

	raw := e.Raw()
	if raw == e.raw {
		return nil
	}
	if word, _ := cutWord(e.formatText()); e.AllDay && looksLikeTime(word) {
		return fmt.Errorf("description of an all-day event starts with a time, %q", word)
	}
	if _, _, err := parseLine(raw, e.local()); err != nil {
		return err
	}
	tokens, err := scan(e.Description)
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		if _, known := attributes[tok.key]; known {
			return fmt.Errorf("description contains %s:, which has a field of its own", tok.key)
		}
	}
	// An unfinished quote would take in the words after it.
	if strings.Contains(e.Description, `:"`) {
		return errors.New(`description contains :"`)
	}

	// Everything else must be read back as it was written.
	e.Description = "event"
	e.raw = ""
	got, _, err := parseLine(e.Raw(), e.local())
	if err != nil {
		return err
	}
	got.raw = ""
	if got.Raw() != e.Raw() {
		return fmt.Errorf("%q would be read back as %q", e.Raw(), got.Raw())
	}
	return nil
}

func validName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, unicode.IsSpace)
}

func formatAttribute(key, value string) string {
	_, known := attributes[key]
	if !strings.ContainsFunc(value, unicode.IsSpace) &&
		!strings.HasPrefix(value, `"`) && (known || plainTagValue(value)) {
		return key + ":" + value
	}
	return key + `:"` + quoter.Replace(value) + `"`
}

var quoter = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r\n", `\n`, "\n", `\n`)

func (p Person) format() string {
	switch {
	case p.Email == "":
		return p.Name
	case p.Name != "":
		return p.Name + " <" + p.Email + ">"
	case !strings.Contains(p.Email, "@"):
		return "<" + p.Email + ">"
	}
	return p.Email
}

func formatDate(t time.Time) string { return t.Format(time.DateOnly) }

func formatClock(t time.Time) string {
	if t.Second() != 0 {
		return t.Format(time.TimeOnly)
	}
	return t.Format("15:04")
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func formatDuration(d time.Duration) string {
	var b strings.Builder
	if d < 0 {
		b.WriteByte('-')
		d = -d
	}
	written := false
	for _, unit := range durationUnits {
		if n := d / unit.length; n > 0 {
			fmt.Fprintf(&b, "%d%c", n, unit.suffix)
			d %= unit.length
			written = true
		}
	}
	if !written {
		return "0m"
	}
	return b.String()
}

func joinFunc[T any](items []T, format func(T) string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = format(item)
	}
	return strings.Join(parts, ",")
}

// Unit is the period that a repeating event follows.
type Unit int

const (
	Day Unit = iota + 1
	Week
	Month
	Year
)

var unitNames = []string{Day: "day", Week: "week", Month: "month", Year: "year"}

// String returns the unit's name, such as "week".
func (u Unit) String() string {
	if u < Day || u > Year {
		return "Unit(" + strconv.Itoa(int(u)) + ")"
	}
	return unitNames[u]
}

// Repeat is a rule for when an event repeats, equivalent to an iCalendar RRULE.
//
// An event occurs on every day of each period that matches all of the rule's
// non-empty lists. Without any, it repeats on the same day as its start. Days
// that don't exist, such as 31 April, are skipped.
type Repeat struct {
	Unit     Unit
	Interval int // 2 means every second period; 0 is the same as 1

	Count int       // total number of occurrences, or 0 for no limit
	Until time.Time // last date it can occur on, or zero for no limit

	Weekdays  []Weekday
	MonthDays []int // 1 to 31, or -1 for the last day of the month
	YearDays  []int // 1 to 366, or -1 for the last day of the year
	Months    []time.Month

	// Positions picks from the matching days of each period: 1 is the first
	// and -1 the last.
	Positions []int

	// WeekStart is the day that weeks begin on, which matters when repeating
	// every second week or more. It's Monday if nil.
	WeekStart *time.Weekday
}

// Weekday is a day of the week. If N isn't 0 it's only the Nth one in the month,
// or in the year for a yearly rule without months. A negative N counts from the
// end, so -1 is the last.
type Weekday struct {
	N   int
	Day time.Weekday
}

var (
	weekdayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	monthNames   = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
)

// parseRepeat returns nil if there is no rule.
func parseRepeat(attrs map[string][]string) (*Repeat, error) {
	every := first(attrs["every"])
	if every == "" {
		for _, key := range []string{"on", "monthday", "yearday", "month", "pos", "weekstart", "count", "until"} {
			if attrs[key] != nil {
				return nil, fmt.Errorf("%s: needs an every:", key)
			}
		}
		return nil, nil
	}

	r := &Repeat{Interval: 1}
	var err error
	digits := every[:len(every)-len(strings.TrimLeft(every, "0123456789"))]
	if digits != "" {
		if r.Interval, err = parseInt(digits, 1, 9999); err != nil {
			return nil, fmt.Errorf("every: %w", err)
		}
	}
	name := strings.TrimSuffix(every[len(digits):], "s")
	if i := slices.Index(unitNames, name); i > 0 {
		r.Unit = Unit(i)
	} else if days, err := parseList(every, parseWeekday); err == nil && attrs["on"] == nil {
		// every:mon,wed is short for every:week on:mon,wed.
		r.Unit, r.Interval, r.Weekdays = Week, 1, days
	} else {
		return nil, fmt.Errorf("invalid every %q, want one like week, 2weeks or mon,wed", every)
	}

	if value := first(attrs["on"]); value != "" {
		if r.Weekdays, err = parseList(value, parseWeekday); err != nil {
			return nil, fmt.Errorf("on: %w", err)
		}
	}
	if value := first(attrs["monthday"]); value != "" {
		if r.MonthDays, err = parseList(value, ordinal(31)); err != nil {
			return nil, fmt.Errorf("monthday: %w", err)
		}
	}
	if value := first(attrs["yearday"]); value != "" {
		if r.YearDays, err = parseList(value, ordinal(366)); err != nil {
			return nil, fmt.Errorf("yearday: %w", err)
		}
	}
	if value := first(attrs["month"]); value != "" {
		if r.Months, err = parseList(value, parseMonth); err != nil {
			return nil, fmt.Errorf("month: %w", err)
		}
	}
	if value := first(attrs["pos"]); value != "" {
		if r.Positions, err = parseList(value, ordinal(366)); err != nil {
			return nil, fmt.Errorf("pos: %w", err)
		}
	}
	if value := first(attrs["weekstart"]); value != "" {
		day, err := parseWeekday(value)
		if err != nil || day.N != 0 {
			return nil, fmt.Errorf("invalid weekstart %q", value)
		}
		r.WeekStart = &day.Day
	}
	if value := first(attrs["count"]); value != "" {
		if r.Count, err = parseInt(value, 1, 1_000_000); err != nil {
			return nil, fmt.Errorf("count: %w", err)
		}
	}
	if value := first(attrs["until"]); value != "" {
		if r.Until, err = parseDate(value); err != nil {
			return nil, fmt.Errorf("until: %w", err)
		}
	}
	return r, r.check()
}

// check reports combinations of fields that have no meaning.
func (r *Repeat) check() error {
	if r.Count != 0 && !r.Until.IsZero() {
		return errors.New("count: and until: can't be used together")
	}
	if r.Unit == Week && len(r.MonthDays) > 0 {
		return errors.New("monthday: can't be used with every:week")
	}
	if r.Unit != Year && len(r.YearDays) > 0 {
		return errors.New("yearday: can only be used with every:year")
	}
	for _, day := range r.Weekdays {
		if day.N != 0 && r.Unit != Month && r.Unit != Year {
			return errors.New("numbered weekdays can only be used with every:month and every:year")
		}
	}
	if len(r.Positions) > 0 && len(r.Weekdays) == 0 && len(r.MonthDays) == 0 && len(r.YearDays) == 0 && len(r.Months) == 0 {
		return errors.New("pos: needs an on:, monthday:, yearday: or month: to pick from")
	}
	return nil
}

func (r *Repeat) format(attr func(key, value string)) {
	plural := ""
	if r.Interval > 1 {
		plural = "s"
	}
	numbered := func(d Weekday) bool { return d.N != 0 }
	switch {
	case r.Unit == Week && r.Interval <= 1 && len(r.Weekdays) > 0 && !slices.ContainsFunc(r.Weekdays, numbered):
		attr("every", joinFunc(r.Weekdays, Weekday.format))
	case r.Interval == 0 || r.Interval == 1:
		attr("every", r.Unit.String())
		attr("on", joinFunc(r.Weekdays, Weekday.format))
	default:
		attr("every", strconv.Itoa(r.Interval)+r.Unit.String()+plural)
		attr("on", joinFunc(r.Weekdays, Weekday.format))
	}
	attr("monthday", joinFunc(r.MonthDays, strconv.Itoa))
	attr("yearday", joinFunc(r.YearDays, strconv.Itoa))
	attr("month", joinFunc(r.Months, func(m time.Month) string { return nameAt(monthNames, int(m)-1) }))
	attr("pos", joinFunc(r.Positions, strconv.Itoa))
	if r.WeekStart != nil {
		attr("weekstart", nameAt(weekdayNames, int(*r.WeekStart)))
	}
	if r.Count != 0 {
		attr("count", strconv.Itoa(r.Count))
	}
	if !r.Until.IsZero() {
		attr("until", formatDate(r.Until))
	}
}

func (d Weekday) format() string {
	name := nameAt(weekdayNames, int(d.Day))
	if d.N != 0 {
		return strconv.Itoa(d.N) + name
	}
	return name
}

// nameAt returns names[i], or a name that won't parse if i is out of range.
func nameAt(names []string, i int) string {
	if i < 0 || i >= len(names) {
		return "invalid"
	}
	return names[i]
}

func parseList[T any](s string, parse func(string) (T, error)) ([]T, error) {
	var items []T
	for part := range strings.SplitSeq(s, ",") {
		item, err := parse(part)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// ordinal returns a parser for numbers from 1 to limit, and -limit to -1.
func ordinal(limit int) func(string) (int, error) {
	return func(s string) (int, error) {
		n, err := parseInt(s, -limit, limit)
		if err == nil && n == 0 {
			err = errors.New("0 is not a position")
		}
		return n, err
	}
}

func parseWeekday(s string) (Weekday, error) {
	number, name := "", s
	if len(s) > 3 {
		number, name = s[:len(s)-3], s[len(s)-3:]
	}
	i := slices.Index(weekdayNames, name)
	if i < 0 {
		return Weekday{}, fmt.Errorf("invalid weekday %q, want one like mon", s)
	}
	day := Weekday{Day: time.Weekday(i)}
	if number != "" {
		n, err := ordinal(53)(number)
		if err != nil {
			return Weekday{}, err
		}
		day.N = n
	}
	return day, nil
}

func parseMonth(s string) (time.Month, error) {
	i := slices.Index(monthNames, s)
	if i < 0 {
		return 0, fmt.Errorf("invalid month %q, want one like jan", s)
	}
	return time.Month(i + 1), nil
}

// Occurrences yields each occurrence of the event that overlaps the time from
// from up to but not including to, in order of their start.
//
// The event's start is always its first occurrence, even if it doesn't match
// the rule. Each occurrence is a copy of the event with its own Start and End,
// and without Repeat, Also and Except.
func (e Event) Occurrences(from, to time.Time) iter.Seq[Event] {
	return func(yield func(Event) bool) {
		for start := range e.starts(to) {
			if !start.Before(to) {
				return
			}
			if slices.ContainsFunc(e.Except, func(t time.Time) bool { return sameDate(t, start) }) {
				continue
			}
			o := e.at(start)
			if o.overlaps(from) && !yield(o) {
				return
			}
		}
	}
}

// Occurrence is a single occurrence of one of a list of events.
type Occurrence struct {
	Event     // with its own Start and End, and without Repeat, Also and Except
	Index int // index in the list of the event that this is an occurrence of
}

// Between returns the occurrences of all events that overlap the time from from
// up to but not including to, ordered by start. An event with Replaces set takes
// the place of that occurrence of the event with the same ID.
func Between(events []Event, from, to time.Time) []Occurrence {
	replaced := make(map[string][]time.Time)
	for _, e := range events {
		if !e.Replaces.IsZero() {
			replaced[e.ID] = append(replaced[e.ID], e.Replaces)
		}
	}
	var found []Occurrence
	for i, e := range events {
		if e.ID != "" && e.Replaces.IsZero() {
			e.Except = slices.Concat(e.Except, replaced[e.ID])
		}
		for o := range e.Occurrences(from, to) {
			found = append(found, Occurrence{Event: o, Index: i})
		}
	}
	slices.SortStableFunc(found, func(a, b Occurrence) int { return a.Start.Compare(b.Start) })
	return found
}

// at returns the occurrence of e that begins at start.
func (e Event) at(start time.Time) Event {
	o := e
	o.Start = start
	o.Repeat, o.Also, o.Except = nil, nil, nil
	if e.End.IsZero() {
		return o
	}
	if e.AllDay {
		days := int(civil(e.End).Sub(civil(e.Start)) / (24 * time.Hour))
		o.End = start.AddDate(0, 0, days)
	} else {
		o.End = start.Add(e.End.Sub(e.Start)).In(e.End.Location())
	}
	return o
}

// overlaps reports whether the event is still going at, or begins after, from.
func (e Event) overlaps(from time.Time) bool {
	end := e.End
	if e.AllDay {
		if end.IsZero() {
			end = e.Start
		}
		end = end.AddDate(0, 0, 1)
	}
	return !e.Start.Before(from) || end.After(from)
}

// starts yields the start of each occurrence in order, ignoring Except. It stops
// at some point after to.
func (e Event) starts(to time.Time) iter.Seq[time.Time] {
	return func(yield func(time.Time) bool) {
		also := slices.SortedFunc(slices.Values(e.Also), time.Time.Compare)
		var last time.Time
		emit := func(t time.Time) bool {
			if t.Equal(last) {
				return true
			}
			last = t
			return yield(t)
		}
		for start := range e.ruleStarts(to) {
			for len(also) > 0 && also[0].Before(start) {
				if !emit(also[0]) {
					return
				}
				also = also[1:]
			}
			if !emit(start) {
				return
			}
		}
		for _, start := range also {
			if !emit(start) {
				return
			}
		}
	}
}

// ruleStarts yields Start and then the starts given by Repeat.
func (e Event) ruleStarts(to time.Time) iter.Seq[time.Time] {
	return func(yield func(time.Time) bool) {
		start := e.Start
		if !e.AllDay {
			loc, _ := e.zones()
			start = start.In(loc)
		}
		if !yield(start) || e.Repeat == nil {
			return
		}

		first := civil(start)
		r := e.Repeat.withDefaults(first)
		count := 1
		for i := 0; ; i++ {
			begin, end := r.period(first, i)
			if !onDate(begin, time.Time{}, start.Location()).Before(to) {
				return
			}
			for _, day := range r.days(begin, end) {
				if !day.After(first) {
					continue
				}
				if r.Count != 0 && count >= r.Count || !r.Until.IsZero() && day.After(civil(r.Until)) {
					return
				}
				count++
				if !yield(onDate(day, start, start.Location())) {
					return
				}
			}
			if r.Count != 0 && count >= r.Count || !r.Until.IsZero() && end.After(civil(r.Until)) {
				return
			}
		}
	}
}

// withDefaults returns a copy of r with what it leaves out taken from the
// event's first day.
func (r Repeat) withDefaults(first time.Time) Repeat {
	r.Interval = max(r.Interval, 1)
	if len(r.Weekdays) > 0 || len(r.MonthDays) > 0 || len(r.YearDays) > 0 {
		return r
	}
	switch r.Unit {
	case Week:
		r.Weekdays = []Weekday{{Day: first.Weekday()}}
	case Year:
		if len(r.Months) == 0 {
			r.Months = []time.Month{first.Month()}
		}
		r.MonthDays = []int{first.Day()}
	case Month:
		r.MonthDays = []int{first.Day()}
	}
	return r
}

// period returns the first day of the rule's ith period, and of the one that
// directly follows it.
func (r Repeat) period(first time.Time, i int) (begin, end time.Time) {
	n := i * r.Interval
	switch r.Unit {
	case Week:
		weekStart := time.Monday
		if r.WeekStart != nil {
			weekStart = *r.WeekStart
		}
		offset := (int(first.Weekday()) - int(weekStart) + 7) % 7
		begin = first.AddDate(0, 0, 7*n-offset)
		return begin, begin.AddDate(0, 0, 7)
	case Month:
		begin = time.Date(first.Year(), first.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
		return begin, begin.AddDate(0, 1, 0)
	case Year:
		begin = time.Date(first.Year()+n, time.January, 1, 0, 0, 0, 0, time.UTC)
		return begin, begin.AddDate(1, 0, 0)
	default:
		begin = first.AddDate(0, 0, n)
		return begin, begin.AddDate(0, 0, 1)
	}
}

// days returns the matching days from begin up to but not including end.
func (r Repeat) days(begin, end time.Time) []time.Time {
	var days []time.Time
	for day := begin; day.Before(end); day = day.AddDate(0, 0, 1) {
		if r.matches(day) {
			days = append(days, day)
		}
	}
	if len(r.Positions) == 0 {
		return days
	}
	var picked []time.Time
	for i, day := range days {
		if slices.Contains(r.Positions, i+1) || slices.Contains(r.Positions, i-len(days)) {
			picked = append(picked, day)
		}
	}
	return picked
}

func (r Repeat) matches(day time.Time) bool {
	monthDay, yearDay := day.Day(), day.YearDay()
	monthLen := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	yearLen := time.Date(day.Year(), time.December, 31, 0, 0, 0, 0, time.UTC).YearDay()

	if len(r.Months) > 0 && !slices.Contains(r.Months, day.Month()) {
		return false
	}
	if len(r.MonthDays) > 0 && !slices.Contains(r.MonthDays, monthDay) &&
		!slices.Contains(r.MonthDays, monthDay-monthLen-1) {
		return false
	}
	if len(r.YearDays) > 0 && !slices.Contains(r.YearDays, yearDay) &&
		!slices.Contains(r.YearDays, yearDay-yearLen-1) {
		return false
	}
	if len(r.Weekdays) == 0 {
		return true
	}
	pos, length := monthDay, monthLen
	if r.Unit == Year && len(r.Months) == 0 {
		pos, length = yearDay, yearLen
	}
	return slices.ContainsFunc(r.Weekdays, func(w Weekday) bool {
		return w.Day == day.Weekday() &&
			(w.N == 0 || w.N == (pos-1)/7+1 || w.N == -((length-pos)/7+1))
	})
}

// civil returns midnight UTC on t's calendar date, so dates can be compared
// without their time zones.
func civil(t time.Time) time.Time { return onDate(t, time.Time{}, time.UTC) }

func sameDate(a, b time.Time) bool { return civil(a).Equal(civil(b)) }
