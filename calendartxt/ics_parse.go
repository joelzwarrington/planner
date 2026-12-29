package calendartxt

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// ParseICS reads the events in an iCalendar (.ics) file, as defined by RFC 5545.
// Events without a time zone are in loc, and so are those in UTC unless they
// repeat.
//
// Anything that an Event can't represent is left out and reported as a warning,
// except for bookkeeping such as when an event was last changed, and properties
// that aren't part of the standard. The error is for input that isn't valid
// iCalendar.
func ParseICS(r io.Reader, loc *time.Location) ([]Event, []Warning, error) {
	br := bufio.NewReader(r)
	if bom, _ := br.Peek(3); string(bom) == "\ufeff" {
		br.Discard(3)
	}
	p := &icsParser{
		loc:     loc,
		locName: zoneName(loc),
		masters: make(map[string]*time.Location),
	}
	var comps []*ical.Component
	dec := ical.NewDecoder(br)
	for n := 0; ; n++ {
		cal, err := dec.Decode()
		if err == io.EOF && n > 0 {
			break
		}
		if err == io.EOF {
			err = errors.New("missing or unfinished calendar")
		}
		if err != nil {
			return nil, nil, fmt.Errorf("calendartxt: %w", err)
		}
		comps = append(comps, cal.Children...)
	}

	// The dates of replaced occurrences are in the original event's time zone.
	for _, comp := range comps {
		if comp.Name == ical.CompEvent && comp.Props.Get(ical.PropRecurrenceID) == nil {
			if prop := comp.Props.Get(ical.PropDateTimeStart); prop != nil {
				p.quiet = true
				if start, _, err := p.start(comp, prop); err == nil {
					p.masters[text(comp, ical.PropUID)] = start.Location()
				}
				p.quiet = false
			}
		}
	}

	var events []Event
	for _, comp := range comps {
		p.uid, p.summary = text(comp, ical.PropUID), oneLine(text(comp, ical.PropSummary))
		switch comp.Name {
		case ical.CompEvent:
			e, err := p.event(comp)
			if err != nil {
				p.warn("%v, left out the event", err)
				continue
			}
			events = append(events, e)
		case ical.CompToDo:
			p.warn("to-dos aren't supported, left it out")
		case ical.CompJournal:
			p.warn("journal entries aren't supported, left it out")
		}
	}
	return events, p.warnings, nil
}

type icsParser struct {
	loc      *time.Location
	locName  string                    // IANA name of loc, if known
	masters  map[string]*time.Location // zones of events by UID
	warnings []Warning

	// The component being parsed, for warnings.
	uid, summary string
	quiet        bool
}

func (p *icsParser) warn(format string, args ...any) {
	if !p.quiet {
		p.warnings = append(p.warnings, Warning{p.uid, p.summary, fmt.Sprintf(format, args...)})
	}
}

// text returns the text of a property, or an empty string if there isn't one.
func text(comp *ical.Component, name string) string {
	if prop := comp.Props.Get(name); prop != nil {
		return strings.TrimSpace(unescape(prop.Value))
	}
	return ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// event converts a component. The error says why the event can't be represented.
func (p *icsParser) event(comp *ical.Component) (Event, error) {
	var e Event
	if err := p.setTimes(&e, comp); err != nil {
		return e, err
	}
	e.ID = oneLine(p.uid)
	if prop := comp.Props.Get(ical.PropRecurrenceID); prop != nil {
		if err := p.setReplaces(&e, prop); err != nil {
			return e, err
		}
	} else if err := p.setRepeat(&e, comp); err != nil {
		return e, err
	}
	p.setDetails(&e, comp)
	p.setReminders(&e, comp)

	// Reading the event back gives it the same fields as it will have once it's
	// saved, such as contexts that are written in the title.
	var buf bytes.Buffer
	err := Write(&buf, []Event{e})
	if err == nil {
		e, err = ParseEvent(strings.TrimSuffix(buf.String(), "\n"), p.loc)
	}
	if err != nil {
		message := strings.TrimPrefix(err.Error(), "calendartxt: ")
		return e, errors.New(strings.TrimPrefix(message, "event 1: "))
	}
	return e, nil
}

// stamp is a date or time as written in the file.
type stamp struct {
	time.Time
	allDay bool
	zone   string // IANA name, or empty if the time is in loc
}

func (p *icsParser) parseStamp(prop *ical.Prop, value string) (stamp, error) {
	value = strings.TrimSpace(value)
	invalid := fmt.Errorf("invalid date or time %q in %s", value, prop.Name)
	if len(value) == len(dateLayout) {
		t, err := time.Parse(dateLayout, value)
		if err != nil {
			return stamp{}, invalid
		}
		return stamp{Time: t, allDay: true}, nil
	}
	s, loc := stamp{}, p.loc
	if clock, ok := strings.CutSuffix(value, "Z"); ok {
		value, s.zone, loc = clock, "UTC", time.UTC
	} else if tzid := prop.Params.Get(ical.ParamTimezoneID); tzid != "" {
		if s.zone, ok = findZone(tzid); ok {
			loc, _ = lookupZone(s.zone)
		} else {
			p.warn("unknown time zone %q, used local time for %s", tzid, prop.Name)
		}
	}
	t, err := time.ParseInLocation(dateTimeLayout, value, loc)
	if err != nil {
		return stamp{}, invalid
	}
	s.Time = t
	return s, nil
}

// start returns when an event starts, with the time zone to write it in. That's
// empty for local time.
func (p *icsParser) start(comp *ical.Component, prop *ical.Prop) (start stamp, zone string, err error) {
	start, err = p.parseStamp(prop, prop.Value)
	if err != nil || start.allDay {
		return start, "", err
	}
	// Many programs write a single event in UTC, whatever zone it was added in.
	// A repeating one has to stay there, as others change with daylight saving.
	repeats := comp.Props.Get(ical.PropRecurrenceRule) != nil || comp.Props.Get(ical.PropRecurrenceDates) != nil
	if start.zone == "" || start.zone == p.locName || start.zone == "UTC" && !repeats {
		start.Time = start.In(p.loc)
		return start, "", nil
	}
	return start, start.zone, nil
}

func (p *icsParser) setTimes(e *Event, comp *ical.Component) error {
	prop := comp.Props.Get(ical.PropDateTimeStart)
	if prop == nil {
		return errors.New("it has no start")
	}
	start, zone, err := p.start(comp, prop)
	if err != nil {
		return err
	}
	e.Start, e.AllDay, e.TimeZone = start.Time, start.allDay, zone

	var end stamp
	if prop := comp.Props.Get(ical.PropDateTimeEnd); prop != nil {
		if end, err = p.parseStamp(prop, prop.Value); err != nil {
			p.warn("%v, left out the end", err)
			return nil
		}
		if end.allDay != start.allDay {
			p.warn("only one of the start and end has a time, left out the end")
			return nil
		}
	} else if prop := comp.Props.Get(ical.PropDuration); prop != nil {
		d, err := parseICSDuration(prop.Value)
		if err != nil {
			p.warn("%v, left out the end", err)
			return nil
		}
		end = start
		end.Time = start.Add(d)
	} else {
		return nil
	}

	if end.Before(start.Time) {
		p.warn("it ends before it starts, left out the end")
		return nil
	}
	if e.AllDay {
		// The file has the day after the last one.
		if last := end.AddDate(0, 0, -1); last.After(start.Time) {
			e.End = last
		}
		return nil
	}
	if end.Equal(start.Time) {
		return nil
	}
	e.End = end.In(e.Start.Location())
	if end.zone != "" && end.zone != "UTC" && end.zone != start.zone && (zone != "" || end.zone != p.locName) {
		e.End, e.EndTimeZone = end.Time, end.zone
	}
	return nil
}

func (p *icsParser) setReplaces(e *Event, prop *ical.Prop) error {
	if e.ID == "" {
		return errors.New("it changes an occurrence of an event without a UID")
	}
	at, err := p.parseStamp(prop, prop.Value)
	if err != nil {
		return err
	}
	if !at.allDay {
		loc, ok := p.masters[p.uid]
		if !ok {
			loc = e.Start.Location()
		}
		at.Time = at.In(loc)
	}
	e.Replaces = civil(at.Time)
	if prop.Params.Get(ical.ParamRange) != "" {
		p.warn("it changes all later occurrences, only changed the one on %s", at.Format(time.DateOnly))
	}
	return nil
}

func (p *icsParser) setRepeat(e *Event, comp *ical.Component) error {
	rules := comp.Props[ical.PropRecurrenceRule]
	if len(rules) > 1 || comp.Props.Get("EXRULE") != nil {
		return errors.New("repeating by several rules isn't supported")
	}
	if len(rules) == 1 {
		repeat, err := p.parseRule(rules[0].Value, e)
		if err != nil {
			return err
		}
		e.Repeat = repeat
	}
	for _, prop := range comp.Props[ical.PropRecurrenceDates] {
		for value := range strings.SplitSeq(prop.Value, ",") {
			value, _, isPeriod := strings.Cut(value, "/")
			at, err := p.parseStamp(&prop, value)
			if err != nil {
				return err
			}
			if isPeriod {
				p.warn("the occurrence on %s has its own length, gave it the event's", at.Format(time.DateOnly))
			}
			switch {
			case e.AllDay:
				e.Also = append(e.Also, civil(at.Time))
			case at.allDay:
				e.Also = append(e.Also, onDate(at.Time, e.Start, e.Start.Location()))
			default:
				e.Also = append(e.Also, at.In(e.Start.Location()))
			}
		}
	}
	for _, prop := range comp.Props[ical.PropExceptionDates] {
		for value := range strings.SplitSeq(prop.Value, ",") {
			at, err := p.parseStamp(&prop, value)
			if err != nil {
				return err
			}
			if !at.allDay && !e.AllDay {
				at.Time = at.In(e.Start.Location())
			}
			if date := civil(at.Time); !slices.Contains(e.Except, date) {
				e.Except = append(e.Except, date)
			}
		}
	}
	return nil
}

func (p *icsParser) parseRule(rule string, e *Event) (*Repeat, error) {
	r := &Repeat{}
	for part := range strings.SplitSeq(strings.ToUpper(strings.TrimSpace(rule)), ";") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		var err error
		switch key {
		case "FREQ":
			var ok bool
			if r.Unit, ok = icsUnits[value]; !ok {
				return nil, fmt.Errorf("%s repeats aren't supported", strings.ToLower(value))
			}
		case "INTERVAL":
			r.Interval, err = strconv.Atoi(value)
		case "COUNT":
			r.Count, err = strconv.Atoi(value)
		case "UNTIL":
			r.Until, err = p.parseUntil(value, e)
		case "BYDAY":
			r.Weekdays, err = parseList(value, parseICSWeekday)
		case "BYMONTHDAY":
			r.MonthDays, err = parseList(value, strconv.Atoi)
		case "BYYEARDAY":
			r.YearDays, err = parseList(value, strconv.Atoi)
		case "BYMONTH":
			r.Months, err = parseList(value, func(s string) (time.Month, error) {
				n, err := strconv.Atoi(s)
				if err == nil && (n < 1 || n > 12) {
					err = strconv.ErrRange
				}
				return time.Month(n), err
			})
		case "BYSETPOS":
			r.Positions, err = parseList(value, strconv.Atoi)
		case "WKST":
			var day Weekday
			day, err = parseICSWeekday(value)
			r.WeekStart = &day.Day
		default:
			return nil, fmt.Errorf("repeating with %s isn't supported", key)
		}
		if err != nil {
			return nil, fmt.Errorf("invalid %s %q in RRULE", key, value)
		}
	}
	if r.Unit == 0 {
		return nil, errors.New("its RRULE has no FREQ")
	}
	return r, nil
}

// parseUntil returns the last date that the event can occur on.
func (p *icsParser) parseUntil(value string, e *Event) (time.Time, error) {
	until, err := p.parseStamp(&ical.Prop{Name: "UNTIL"}, value)
	if err != nil || until.allDay || e.AllDay {
		return civil(until.Time), err
	}
	if until.zone == "" {
		// Without a zone it's in the same one as the start.
		until.Time = time.Date(until.Year(), until.Month(), until.Day(),
			until.Hour(), until.Minute(), until.Second(), 0, e.Start.Location())
	}
	until.Time = until.In(e.Start.Location())
	date := civil(until.Time)
	if onDate(until.Time, e.Start, e.Start.Location()).After(until.Time) {
		date = date.AddDate(0, 0, -1)
	}
	return date, nil
}

// parseICSWeekday parses a day such as MO or -1FR.
func parseICSWeekday(s string) (Weekday, error) {
	if len(s) < 2 {
		return Weekday{}, strconv.ErrSyntax
	}
	number, name := s[:len(s)-2], s[len(s)-2:]
	i := slices.Index(icsWeekdays, name)
	if i < 0 {
		return Weekday{}, strconv.ErrSyntax
	}
	day := Weekday{Day: time.Weekday(i)}
	if number != "" {
		n, err := strconv.Atoi(number)
		if err != nil {
			return day, err
		}
		day.N = n
	}
	return day, nil
}

// parseICSDuration parses a duration such as -PT15M or P1W.
func parseICSDuration(s string) (time.Duration, error) {
	invalid := fmt.Errorf("invalid duration %q", s)
	rest := strings.ToUpper(strings.TrimSpace(s))
	rest, negative := strings.CutPrefix(rest, "-")
	rest, ok := strings.CutPrefix(strings.TrimPrefix(rest, "+"), "P")
	if !ok || rest == "" {
		return 0, invalid
	}
	const day = 24 * time.Hour
	lengths := map[byte]time.Duration{'W': 7 * day, 'D': day}
	var total time.Duration
	for rest != "" {
		if rest[0] == 'T' {
			lengths = map[byte]time.Duration{'H': time.Hour, 'M': time.Minute, 'S': time.Second}
			if rest = rest[1:]; rest == "" {
				return 0, invalid
			}
		}
		i := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
		if i < 1 {
			return 0, invalid
		}
		n, err := strconv.ParseInt(rest[:i], 10, 64)
		length := lengths[rest[i]]
		if err != nil || length == 0 || time.Duration(n) > (math.MaxInt64-total)/length {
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

func (p *icsParser) setDetails(e *Event, comp *ical.Component) {
	e.Description = plainText(p.summary, e.AllDay)
	if e.Description == "" {
		e.Description = "Untitled"
	}
	e.Projects = p.projects(comp, strings.Fields(e.Description))
	e.Location = text(comp, ical.PropLocation)
	e.Notes = text(comp, ical.PropDescription)
	if prop := comp.Props.Get(ical.PropURL); prop != nil {
		e.URL = strings.TrimSpace(prop.Value)
	}
	if prop := comp.Props.Get(ical.PropGeo); prop != nil {
		lat, lon, _ := strings.Cut(prop.Value, ";")
		latitude, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
		longitude, err2 := strconv.ParseFloat(strings.TrimSpace(lon), 64)
		if err1 != nil || err2 != nil || !(math.Abs(latitude) <= 90) || !(math.Abs(longitude) <= 180) {
			p.warn("invalid coordinates %q, left them out", prop.Value)
		} else {
			e.Geo = &Geo{Latitude: latitude, Longitude: longitude}
		}
	}
	for _, prop := range comp.Props[ical.PropAttach] {
		value := strings.TrimSpace(prop.Value)
		if prop.Params.Get(ical.ParamEncoding) != "" || strings.EqualFold(prop.Params.Get(ical.ParamValue), "BINARY") {
			p.warn("attachments inside the file aren't supported, left one out")
		} else if value != "" {
			e.Attachments = append(e.Attachments, value)
		}
	}

	if prop := comp.Props.Get(ical.PropOrganizer); prop != nil {
		e.Organizer = person(prop)
	}
	for _, prop := range comp.Props[ical.PropAttendee] {
		a := Attendee{
			Person:   person(&prop),
			Response: icsResponses[strings.ToUpper(prop.Params.Get(ical.ParamParticipationStatus))],
			Role:     icsRoles[strings.ToUpper(prop.Params.Get(ical.ParamRole))],
		}
		if a.Person == (Person{}) {
			p.warn("an attendee has no name or email, left them out")
			continue
		}
		e.Attendees = append(e.Attendees, a)
	}

	switch status := Status(strings.ToLower(text(comp, ical.PropStatus))); status {
	case Tentative, Confirmed, Cancelled:
		e.Status = status
	}
	switch visibility := Visibility(strings.ToLower(text(comp, ical.PropClass))); visibility {
	case Public, Private, Confidential:
		e.Visibility = visibility
	case "":
	default:
		// The standard says to treat values that aren't known as private.
		e.Visibility = Private
	}
	e.Free = strings.EqualFold(text(comp, ical.PropTransparency), "TRANSPARENT")
	if n, err := strconv.Atoi(text(comp, ical.PropPriority)); err == nil && n >= 1 && n <= 9 {
		e.Priority = n
	}
	for _, prop := range comp.Props[tagProp] {
		if key, value, ok := strings.Cut(unescape(prop.Value), ":"); ok {
			if e.Tags == nil {
				e.Tags = make(map[string]string)
			}
			e.Tags[key] = value
		}
	}
	for _, name := range []string{ical.PropComment, ical.PropContact, ical.PropResources, ical.PropConference} {
		if text(comp, name) != "" {
			p.warn("%s isn't supported, left it out", name)
		}
	}
}

// plainText changes words that would have a meaning in calendar.txt, such as
// "status:done", to ones that don't. Projects and contexts are left.
func plainText(s string, allDay bool) string {
	words := strings.Fields(strings.ReplaceAll(s, `:"`, `: "`))
	for i, word := range words {
		if word[0] == '+' || word[0] == '@' {
			continue
		}
		var plain strings.Builder
		for {
			e, err := ParseEvent("2000-01-01 text "+word, time.UTC)
			if err == nil && e.Description == "text "+word {
				break
			}
			key, value, ok := strings.Cut(word, ":")
			if !ok {
				break
			}
			plain.WriteString(key + ": ")
			word = value
		}
		words[i] = plain.String() + word
	}
	if allDay && len(words) > 0 {
		// It would be read as the event's time.
		if digits, _, ok := strings.Cut(words[0], ":"); ok && digits != "" && strings.Trim(digits, "0123456789") == "" {
			words[0] = "(" + words[0] + ")"
		}
	}
	return strings.Join(words, " ")
}

// projects returns the event's categories, except for those already in its title.
func (p *icsParser) projects(comp *ical.Component, title []string) []string {
	var projects []string
	for _, prop := range comp.Props[ical.PropCategories] {
		for _, item := range splitList(prop.Value) {
			name := strings.Join(strings.Fields(unescape(item)), "-")
			if name != "" && !slices.Contains(projects, name) && !slices.Contains(title, "+"+name) {
				projects = append(projects, name)
			}
		}
	}
	return projects
}

// person converts an address such as mailto:jane@example.com with a name.
func person(prop *ical.Prop) Person {
	clean := strings.NewReplacer("<", "", ">", "", ";", ",", `"`, "")
	name := oneLine(clean.Replace(prop.Params.Get(ical.ParamCommonName)))
	address := strings.TrimSpace(prop.Value)
	if len(address) >= 7 && strings.EqualFold(address[:7], "mailto:") {
		address = address[7:]
	}
	if len(address) >= 8 && strings.EqualFold(address[:8], "invalid:") {
		address = ""
	}
	address = strings.Join(strings.Fields(clean.Replace(address)), "")
	if strings.EqualFold(name, address) {
		name = ""
	}
	return Person{Name: name, Email: address}
}

func (p *icsParser) setReminders(e *Event, comp *ical.Component) {
	for _, alarm := range comp.Children {
		trigger := alarm.Props.Get(ical.PropTrigger)
		if alarm.Name != ical.CompAlarm || trigger == nil || strings.EqualFold(text(alarm, ical.PropAction), "NONE") {
			continue
		}
		var before time.Duration
		if d, err := parseICSDuration(trigger.Value); err == nil {
			before = -d
			if strings.EqualFold(trigger.Params.Get(ical.ParamRelated), "END") {
				before -= p.duration(e)
			}
		} else if at, err := p.parseStamp(trigger, trigger.Value); err == nil && !at.allDay {
			before = e.Start.Sub(at.Time)
		} else {
			p.warn("invalid reminder %q, left it out", trigger.Value)
			continue
		}
		if !slices.Contains(e.Reminders, before) {
			e.Reminders = append(e.Reminders, before)
		}
	}
}

func (p *icsParser) duration(e *Event) time.Duration {
	switch {
	case e.AllDay && e.End.IsZero():
		return 24 * time.Hour
	case e.AllDay:
		return e.End.AddDate(0, 0, 1).Sub(e.Start)
	case e.End.IsZero():
		return 0
	}
	return e.End.Sub(e.Start)
}
