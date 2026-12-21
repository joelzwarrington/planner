package ics

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-ical"

	"joelw.dev/planner/calendartxt"
)

// Write writes events to w as an iCalendar file. If any event can't be
// represented, it returns an error without writing anything.
//
// An event's ID is used as its UID. One without an ID gets a UID made from its
// contents, which stays the same until the event is changed. Projects are written
// as categories, and along with contexts are also left in the title.
func Write(w io.Writer, events []calendartxt.Event) error {
	if err := calendartxt.Write(io.Discard, events); err != nil {
		return fmt.Errorf("ics: %w", err)
	}
	wr := &writer{
		now:     time.Now().UTC(),
		masters: make(map[string]calendartxt.Event),
		zones:   make(map[string][2]time.Time),
	}
	for i, e := range events {
		if e.ID == "" || !e.Replaces.IsZero() {
			continue
		}
		if _, exists := wr.masters[e.ID]; exists {
			return fmt.Errorf("ics: event %d: another event has the same id %q", i+1, e.ID)
		}
		wr.masters[e.ID] = e
	}

	cal := ical.NewCalendar()
	set(cal.Component, ical.PropVersion, "2.0")
	set(cal.Component, ical.PropProductID, "-//joelw.dev//planner//EN")
	var comps []*ical.Component
	uids := UIDs(events)
	for i, e := range events {
		comps = append(comps, wr.event(e, uids[i]))
	}
	for _, name := range slices.Sorted(maps.Keys(wr.zones)) {
		cal.Children = append(cal.Children, wr.timezone(name))
	}
	cal.Children = append(cal.Children, comps...)

	var buf bytes.Buffer
	if len(events) == 0 {
		// The encoder doesn't allow this.
		buf.WriteString("BEGIN:VCALENDAR\r\nPRODID:-//joelw.dev//planner//EN\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n")
	} else if err := ical.NewEncoder(&buf).Encode(cal); err != nil {
		return fmt.Errorf("ics: %w", err)
	}
	_, err := w.Write(fold(buf.Bytes()))
	return err
}

// UIDs returns the UID that [Write] gives each of the events. For one without an
// ID, that's how to recognize it in a file that was written earlier.
func UIDs(events []calendartxt.Event) []string {
	uids := make([]string, len(events))
	made := make(map[string]bool)
	for i, e := range events {
		uids[i] = e.ID
		// Events that are the same get different ones.
		for n := 0; uids[i] == ""; n++ {
			sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%d", e.Raw(), n))
			if uid := fmt.Sprintf("%x@calendartxt", sum[:12]); !made[uid] {
				made[uid] = true
				uids[i] = uid
			}
		}
	}
	return uids
}

type writer struct {
	now     time.Time
	masters map[string]calendartxt.Event // by ID, without replaced occurrences
	zones   map[string][2]time.Time      // first and last times used in each zone
}

func set(comp *ical.Component, name, value string) *ical.Prop {
	prop := &ical.Prop{Name: name, Params: make(ical.Params), Value: value}
	comp.Props.Add(prop)
	return prop
}

func setText(comp *ical.Component, name, value string) {
	if value != "" {
		set(comp, name, escape(value))
	}
}

func (w *writer) event(e calendartxt.Event, uid string) *ical.Component {
	comp := ical.NewComponent(ical.CompEvent)
	setText(comp, ical.PropUID, uid)
	set(comp, ical.PropDateTimeStamp, w.now.Format(dateTimeLayout)+"Z")

	if e.AllDay {
		last := e.End
		if last.IsZero() {
			last = e.Start
		}
		w.setTime(comp, ical.PropDateTimeStart, "", true, e.Start)
		w.setTime(comp, ical.PropDateTimeEnd, "", true, last.AddDate(0, 0, 1))
	} else {
		start, zone := w.zone(e, e.Start, e.TimeZone)
		e.Start = start
		w.setTime(comp, ical.PropDateTimeStart, zone, false, start)
		if !e.End.IsZero() {
			end, endZone := start, zone
			if e.EndTimeZone != "" {
				end, endZone = w.zone(e, e.End, e.EndTimeZone)
			} else {
				end = e.End.In(start.Location())
			}
			w.setTime(comp, ical.PropDateTimeEnd, endZone, false, end)
		}
		w.setRepeat(comp, e, zone)
	}
	if e.AllDay {
		w.setRepeat(comp, e, "")
	}
	w.setReplaces(comp, e)

	setText(comp, ical.PropSummary, e.Summary())
	setText(comp, ical.PropLocation, e.Location)
	setText(comp, ical.PropDescription, e.Notes)
	if len(e.Projects) > 0 {
		var names []string
		for _, name := range e.Projects {
			names = append(names, escape(name))
		}
		set(comp, ical.PropCategories, strings.Join(names, ","))
	}
	if e.Geo != nil {
		set(comp, ical.PropGeo, formatFloat(e.Geo.Latitude)+";"+formatFloat(e.Geo.Longitude))
	}
	if e.URL != "" {
		set(comp, ical.PropURL, e.URL)
	}
	for _, value := range e.Attachments {
		set(comp, ical.PropAttach, value)
	}
	if e.Organizer != (calendartxt.Person{}) {
		setPerson(comp, ical.PropOrganizer, e.Organizer)
	}
	for _, a := range e.Attendees {
		prop := setPerson(comp, ical.PropAttendee, a.Person)
		if value := keyOf(responses, a.Response); value != "" {
			prop.Set(ical.ParamParticipationStatus, value)
		}
		if value := keyOf(roles, a.Role); value != "" {
			prop.Set(ical.ParamRole, value)
		}
	}
	setText(comp, ical.PropStatus, strings.ToUpper(string(e.Status)))
	setText(comp, ical.PropClass, strings.ToUpper(string(e.Visibility)))
	if e.Free {
		set(comp, ical.PropTransparency, "TRANSPARENT")
	}
	if e.Priority != 0 {
		set(comp, ical.PropPriority, strconv.Itoa(e.Priority))
	}
	for _, key := range slices.Sorted(maps.Keys(e.Tags)) {
		setText(comp, tagProp, key+":"+e.Tags[key])
	}
	for _, before := range e.Reminders {
		alarm := ical.NewComponent(ical.CompAlarm)
		set(alarm, ical.PropAction, "DISPLAY")
		setText(alarm, ical.PropDescription, cmp.Or(e.Summary(), "Reminder"))
		set(alarm, ical.PropTrigger, formatDuration(-before))
		comp.Children = append(comp.Children, alarm)
	}
	return comp
}

// zone returns t in the zone that it should be written in and the zone's name.
// The name is "UTC", or empty for a time that's local wherever it's read.
func (w *writer) zone(e calendartxt.Event, t time.Time, name string) (time.Time, string) {
	if name == "" {
		name = zoneName(t.Location())
	}
	if loc, ok := loadZone(name); ok {
		return t.In(loc), name
	}
	if e.Repeat == nil && len(e.Also) == 0 {
		return t.UTC(), "UTC"
	}
	return t, ""
}

func (w *writer) setTime(comp *ical.Component, name, zone string, allDay bool, times ...time.Time) {
	var values []string
	for _, t := range times {
		switch {
		case allDay:
			values = append(values, t.Format(dateLayout))
		case zone == "UTC":
			values = append(values, t.UTC().Format(dateTimeLayout)+"Z")
		default:
			values = append(values, t.Format(dateTimeLayout))
		}
		if !allDay && zone != "" && zone != "UTC" {
			used, ok := w.zones[zone]
			if !ok || t.Before(used[0]) {
				used[0] = t
			}
			if !ok || t.After(used[1]) {
				used[1] = t
			}
			w.zones[zone] = used
		}
	}
	prop := set(comp, name, strings.Join(values, ","))
	if allDay {
		prop.Params.Set(ical.ParamValue, "DATE")
	} else if zone != "" && zone != "UTC" {
		prop.Params.Set(ical.ParamTimezoneID, zone)
	}
}

// setRepeat needs e.Start to be in the given zone.
func (w *writer) setRepeat(comp *ical.Component, e calendartxt.Event, zone string) {
	if e.Repeat != nil {
		set(comp, ical.PropRecurrenceRule, formatRule(e, zone))
	}
	var also []time.Time
	for _, t := range e.Also {
		if !e.AllDay {
			t = t.In(e.Start.Location())
		}
		also = append(also, t)
	}
	if len(also) > 0 {
		w.setTime(comp, ical.PropRecurrenceDates, zone, e.AllDay, also...)
	}
	var except []time.Time
	for _, date := range e.Except {
		if e.AllDay {
			except = append(except, date)
			continue
		}
		// Exceptions are for a time, so skip each one that's on the date.
		at := onDate(date, e.Start)
		except = append(except, at)
		for _, t := range also {
			if sameDate(t, date) && !t.Equal(at) {
				except = append(except, t)
			}
		}
	}
	if len(except) > 0 {
		w.setTime(comp, ical.PropExceptionDates, zone, e.AllDay, except...)
	}
}

func (w *writer) setReplaces(comp *ical.Component, e calendartxt.Event) {
	if e.Replaces.IsZero() {
		return
	}
	original, ok := w.masters[e.ID]
	if !ok {
		original = e
	}
	if original.AllDay {
		w.setTime(comp, ical.PropRecurrenceID, "", true, e.Replaces)
		return
	}
	start, zone := w.zone(original, original.Start, original.TimeZone)
	at := onDate(e.Replaces, start)
	for _, t := range original.Also {
		// An extra occurrence can be at another time of day, but the rule's own
		// one comes first if both are on the date.
		if t = t.In(start.Location()); sameDate(t, e.Replaces) && !occursAt(original, at) {
			at = t
		}
	}
	w.setTime(comp, ical.PropRecurrenceID, zone, false, at)
}

func occursAt(e calendartxt.Event, t time.Time) bool {
	e.Except = nil
	for o := range e.Occurrences(t, t.Add(time.Second)) {
		if o.Start.Equal(t) {
			return true
		}
	}
	return false
}

func formatRule(e calendartxt.Event, zone string) string {
	r := e.Repeat
	parts := []string{"FREQ=" + keyOf(units, r.Unit)}
	add := func(key, value string) {
		if value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	if r.Interval > 1 {
		add("INTERVAL", strconv.Itoa(r.Interval))
	}
	if r.Count != 0 {
		add("COUNT", strconv.Itoa(r.Count))
	}
	if !r.Until.IsZero() {
		// Except for all-day events, it's a time that must be in UTC if the
		// start has a zone.
		until := time.Date(r.Until.Year(), r.Until.Month(), r.Until.Day(), 23, 59, 59, 0, e.Start.Location())
		switch {
		case e.AllDay:
			add("UNTIL", r.Until.Format(dateLayout))
		case zone == "":
			add("UNTIL", until.Format(dateTimeLayout))
		default:
			add("UNTIL", until.UTC().Format(dateTimeLayout)+"Z")
		}
	}
	add("BYMONTH", joinFunc(r.Months, func(m time.Month) string { return strconv.Itoa(int(m)) }))
	add("BYYEARDAY", joinFunc(r.YearDays, strconv.Itoa))
	add("BYMONTHDAY", joinFunc(r.MonthDays, strconv.Itoa))
	add("BYDAY", joinFunc(r.Weekdays, func(d calendartxt.Weekday) string {
		if d.N != 0 {
			return strconv.Itoa(d.N) + weekdays[d.Day]
		}
		return weekdays[d.Day]
	}))
	add("BYSETPOS", joinFunc(r.Positions, strconv.Itoa))
	if r.WeekStart != nil {
		add("WKST", weekdays[*r.WeekStart])
	}
	return strings.Join(parts, ";")
}

func joinFunc[T any](items []T, format func(T) string) string {
	var words []string
	for _, item := range items {
		words = append(words, format(item))
	}
	return strings.Join(words, ",")
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func formatDuration(d time.Duration) string {
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	const day = 24 * time.Hour
	s := sign + "P"
	if d >= day {
		s += strconv.Itoa(int(d/day)) + "D"
		if d %= day; d < time.Second {
			return s
		}
	}
	s += "T"
	if d >= time.Hour {
		s += strconv.Itoa(int(d/time.Hour)) + "H"
	}
	minutes, seconds := int(d%time.Hour/time.Minute), int(d%time.Minute/time.Second)
	if minutes > 0 || seconds > 0 || d < time.Hour {
		s += strconv.Itoa(minutes) + "M"
	}
	if seconds > 0 {
		s += strconv.Itoa(seconds) + "S"
	}
	return s
}

func setPerson(comp *ical.Component, name string, p calendartxt.Person) ical.Params {
	address := noAddress
	if p.Email != "" {
		address = p.Email
		if strings.Contains(address, "@") || !strings.Contains(address, ":") {
			address = "mailto:" + address
		}
	}
	prop := set(comp, name, address)
	if p.Name != "" {
		prop.Params.Set(ical.ParamCommonName, strings.ReplaceAll(oneLine(p.Name), `"`, "'"))
	}
	return prop.Params
}

// timezone describes a zone for programs that don't know its name. It lists each
// change to the clocks, up to ten years from now or the last time it's used.
func (w *writer) timezone(name string) *ical.Component {
	comp := ical.NewComponent(ical.CompTimezone)
	set(comp, ical.PropTimezoneID, name)
	loc, _ := loadZone(name)
	used := w.zones[name]
	last := w.now.AddDate(10, 0, 0)
	if used[1].After(last) {
		last = used[1]
	}
	for t := used[0].In(loc); ; {
		start, end := t.ZoneBounds()
		abbreviation, offset := t.Zone()
		before := offset
		if start.IsZero() {
			start = time.Date(1970, time.January, 1, 0, 0, 0, 0, loc)
		} else {
			_, before = start.Add(-time.Second).Zone()
		}
		kind := ical.CompTimezoneStandard
		if t.IsDST() {
			kind = ical.CompTimezoneDaylight
		}
		change := ical.NewComponent(kind)
		// It's written as it would be read on a clock that hasn't been changed.
		set(change, ical.PropDateTimeStart, start.In(time.FixedZone("", before)).Format(dateTimeLayout))
		set(change, ical.PropTimezoneOffsetFrom, formatOffset(before))
		set(change, ical.PropTimezoneOffsetTo, formatOffset(offset))
		setText(change, ical.PropTimezoneName, abbreviation)
		comp.Children = append(comp.Children, change)
		if end.IsZero() || end.After(last) {
			return comp
		}
		t = end
	}
}

func formatOffset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign, seconds = "-", -seconds
	}
	s := fmt.Sprintf("%s%02d%02d", sign, seconds/3600, seconds/60%60)
	if seconds%60 != 0 {
		s += fmt.Sprintf("%02d", seconds%60)
	}
	return s
}

// fold splits lines longer than 75 bytes, without splitting a character.
func fold(data []byte) []byte {
	var out bytes.Buffer
	for line := range bytes.Lines(data) {
		line = bytes.TrimSuffix(line, []byte("\r\n"))
		limit := 75
		for len(line) > limit {
			i := limit
			for i > limit-utf8.UTFMax && !utf8.RuneStart(line[i]) {
				i--
			}
			out.Write(line[:i])
			out.WriteString("\r\n ")
			line = line[i:]
			limit = 74 // after the space
		}
		out.Write(line)
		out.WriteString("\r\n")
	}
	return out.Bytes()
}
