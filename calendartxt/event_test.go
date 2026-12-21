package calendartxt_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"joelw.dev/planner/calendartxt"
)

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func at(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

func zone(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func parse(t testing.TB, line string) calendartxt.Event {
	t.Helper()
	e, err := calendartxt.ParseEvent(line, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// dump formats an event's exported fields, so parsed events can be compared
// with literals.
func dump(t testing.TB, e calendartxt.Event) string {
	t.Helper()
	if e.Tags == nil {
		e.Tags = map[string]string{}
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseEvent(t *testing.T) {
	toronto, paris := zone(t, "America/Toronto"), zone(t, "Europe/Paris")
	sunday := time.Sunday

	tests := []struct {
		name string
		line string
		want calendartxt.Event
	}{
		{
			"all day",
			"2026-12-25 Christmas",
			calendartxt.Event{Start: date(2026, 12, 25), AllDay: true, Description: "Christmas"},
		},
		{
			"several days",
			"2026-12-24..2026-12-26 Christmas",
			calendartxt.Event{
				Start: date(2026, 12, 24), End: date(2026, 12, 26), AllDay: true, Description: "Christmas",
			},
		},
		{
			"start only",
			"2026-12-21 17:00 Jogging",
			calendartxt.Event{Start: at(2026, 12, 21, 17, 0), Description: "Jogging"},
		},
		{
			"start and end",
			"2026-12-21 09:00-12:30 Review",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), End: at(2026, 12, 21, 12, 30), Description: "Review",
			},
		},
		{
			"past midnight",
			"2026-12-31 22:00-02:00 Party",
			calendartxt.Event{
				Start: at(2026, 12, 31, 22, 0), End: at(2027, 1, 1, 2, 0), Description: "Party",
			},
		},
		{
			"over several days with times",
			"2026-12-21 09:00..2026-12-23 17:00 Conference",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), End: at(2026, 12, 23, 17, 0), Description: "Conference",
			},
		},
		{
			"seconds",
			"2026-12-21 09:00:30 Launch",
			calendartxt.Event{Start: at(2026, 12, 21, 9, 0).Add(30 * time.Second), Description: "Launch"},
		},
		{
			"time zones",
			"2027-03-01 18:30-07:45 Fly tz:America/Toronto endtz:Europe/Paris",
			calendartxt.Event{
				Start:       time.Date(2027, 3, 1, 18, 30, 0, 0, toronto),
				End:         time.Date(2027, 3, 2, 7, 45, 0, 0, paris),
				TimeZone:    "America/Toronto",
				EndTimeZone: "Europe/Paris",
				Description: "Fly",
			},
		},
		{
			"projects, contexts and tags",
			"2026-12-21 Meet @bob about +Launch at 10:30 https://go.dev color:red note:\"a: b\"",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true,
				Description: "Meet about at 10:30 https://go.dev",
				Projects:    []string{"Launch"},
				Contexts:    []string{"bob"},
				Tags:        map[string]string{"color": "red", "note": "a: b"},
			},
		},
		{
			"attribute without a value is text",
			"2026-12-21 Lunch with: Bob",
			calendartxt.Event{Start: date(2026, 12, 21), AllDay: true, Description: "Lunch with: Bob"},
		},
		{
			"place",
			`2026-12-21 Lunch loc:"Café Olimpico, Montreal" geo:45.5,-73.6 url:https://example.com/a?b=c:d`,
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "Lunch",
				Location: "Café Olimpico, Montreal",
				Geo:      &calendartxt.Geo{Latitude: 45.5, Longitude: -73.6},
				URL:      "https://example.com/a?b=c:d",
			},
		},
		{
			"escapes",
			`2026-12-21 Trip notes:"a\nb \"c\" \\n \d" attach:C:\new attach:"my file.pdf"`,
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "Trip",
				Notes:       "a\nb \"c\" \\n \\d",
				Attachments: []string{`C:\new`, "my file.pdf"},
			},
		},
		{
			"people",
			`2026-12-21 Sync organizer:"Jane Doe <jane@example.com>" with:bob@example.com with:"Al;optional;maybe"`,
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "Sync",
				Organizer: calendartxt.Person{Name: "Jane Doe", Email: "jane@example.com"},
				Attendees: []calendartxt.Attendee{
					{Person: calendartxt.Person{Email: "bob@example.com"}},
					{
						Person:   calendartxt.Person{Name: "Al"},
						Response: calendartxt.Maybe,
						Role:     calendartxt.Optional,
					},
				},
			},
		},
		{
			"scheduling details",
			"2026-12-21 Sync status:tentative visibility:private show:free pri:1 remind:1h30m,1d remind:-5m",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "Sync",
				Status:     calendartxt.Tentative,
				Visibility: calendartxt.Private,
				Free:       true,
				Priority:   1,
				Reminders:  []time.Duration{90 * time.Minute, 24 * time.Hour, -5 * time.Minute},
			},
		},
		{
			"weekdays",
			"2026-12-21 Gym every:mon,wed until:2027-06-30",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "Gym",
				Repeat: &calendartxt.Repeat{
					Unit: calendartxt.Week, Interval: 1, Until: date(2027, 6, 30),
					Weekdays: []calendartxt.Weekday{{Day: time.Monday}, {Day: time.Wednesday}},
				},
			},
		},
		{
			"every part of a rule",
			"2026-12-21 A every:2years on:-1fri,2mon monthday:1,-1 yearday:100 month:jan,dec pos:1,-1 weekstart:sun count:5",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "A",
				Repeat: &calendartxt.Repeat{
					Unit: calendartxt.Year, Interval: 2, Count: 5,
					Weekdays:  []calendartxt.Weekday{{N: -1, Day: time.Friday}, {N: 2, Day: time.Monday}},
					MonthDays: []int{1, -1},
					YearDays:  []int{100},
					Months:    []time.Month{time.January, time.December},
					Positions: []int{1, -1},
					WeekStart: &sunday,
				},
			},
		},
		{
			"extra and skipped dates",
			"2026-12-21 09:00 A also:2026-12-22,2026-12-23T10:00 except:2026-12-21",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), Description: "A",
				Also:   []time.Time{at(2026, 12, 22, 9, 0), at(2026, 12, 23, 10, 0)},
				Except: []time.Time{date(2026, 12, 21)},
			},
		},
		{
			"replacement",
			"2026-12-21 A id:sync replaces:2026-12-20",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "A",
				ID: "sync", Replaces: date(2026, 12, 20),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, want := dump(t, parse(t, tt.line)), dump(t, tt.want)
			if got != want {
				t.Errorf("ParseEvent(%q)\n got %s\nwant %s", tt.line, got, want)
			}
		})
	}
}

func TestParseEventInvalid(t *testing.T) {
	tests := []struct {
		line    string
		wantErr string
	}{
		{"", "invalid date"},
		{"Christmas", "invalid date"},
		{"2026-02-31 A", "invalid date"},
		{"0001-01-01 A", "invalid date"},
		{"2026-12-21", "no text"},
		{"2026-12-21 09:00", "no text"},
		{"2026-12-21..oops A", "invalid date"},
		{"2026-12-21..2026-12-20 A", "ends before"},
		{"2026-12-21 9:00 A", "invalid time"},
		{"2026-12-21 25:00 A", "invalid time"},
		{"2026-12-21 09:00- A", "invalid time"},
		{"2026-12-21 09:00-1000 A", "invalid time"},
		{"2026-12-21 09:00..oops 10:00 A", "invalid date"},
		{"2026-12-21 09:00..2026-12-22", "missing end time"},
		{"2026-12-21 09:00..2026-12-20 10:00 A", "ends before"},
		{"2026-12-21 A tz:UTC", "all-day"},
		{"2026-12-21 09:00 A tz:Nowhere", "unknown time zone"},
		{"2026-12-21 09:00 A tz:Local", "unknown time zone"},
		{"2026-12-21 09:00 A endtz:UTC", "needs an end"},
		{"2026-12-21 09:00-10:00 A endtz:Nowhere", "unknown time zone"},
		{`2026-12-21 A loc:"unfinished`, "quoted"},
		{`2026-12-21 A loc:""`, "quoted"},
		{"2026-12-21 A loc:a loc:b", "repeated"},
		{"2026-12-21 A geo:91,0", "invalid geo"},
		{"2026-12-21 A geo:NaN,0", "invalid geo"},
		{"2026-12-21 A geo:1", "invalid geo"},
		{"2026-12-21 A status:done", "invalid status"},
		{"2026-12-21 A visibility:secret", "invalid visibility"},
		{"2026-12-21 A show:maybe", "show:"},
		{"2026-12-21 A pri:10", "pri:"},
		{"2026-12-21 A remind:soon", "invalid duration"},
		{"2026-12-21 A remind:-", "invalid duration"},
		{"2026-12-21 A remind:15", "invalid duration"},
		{"2026-12-21 A remind:15y", "invalid duration"},
		{"2026-12-21 A remind:999999999999w", "invalid duration"},
		{"2026-12-21 A remind:99999999999999999999m", "invalid duration"},
		{"2026-12-21 A with:;accepted", "no name or email"},
		{"2026-12-21 A with:bob;late", "invalid response or role"},
		{"2026-12-21 A every:fortnight", "invalid every"},
		{"2026-12-21 A every:0days", "every:"},
		{"2026-12-21 A every:mon on:tue", "invalid every"},
		{"2026-12-21 A on:mon", "needs an every:"},
		{"2026-12-21 A every:week on:someday", "invalid weekday"},
		{"2026-12-21 A every:month on:0mon", "on:"},
		{"2026-12-21 A every:week on:1mon", "numbered weekdays"},
		{"2026-12-21 A every:month monthday:32", "monthday:"},
		{"2026-12-21 A every:week monthday:1", "monthday:"},
		{"2026-12-21 A every:year yearday:367", "yearday:"},
		{"2026-12-21 A every:month yearday:1", "yearday:"},
		{"2026-12-21 A every:year month:foo", "invalid month"},
		{"2026-12-21 A every:month pos:x", "pos:"},
		{"2026-12-21 A every:month pos:1", "pos:"},
		{"2026-12-21 A every:week weekstart:1mon", "invalid weekstart"},
		{"2026-12-21 A every:week count:0", "count:"},
		{"2026-12-21 A every:week until:later", "until:"},
		{"2026-12-21 A every:week count:2 until:2027-01-01", "together"},
		{"2026-12-21 A also:later", "also:"},
		{"2026-12-21 A also:2026-12-22T09:00", "also:"},
		{"2026-12-21 09:00 A also:2026-12-22T9", "also:"},
		{"2026-12-21 A except:later", "except:"},
		{"2026-12-21 A id:a replaces:later", "replaces:"},
		{"2026-12-21 A replaces:2026-12-20", "needs an id"},
		{"2026-12-21 A id:a replaces:2026-12-20 every:day", "repeating"},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			_, err := calendartxt.ParseEvent(tt.line, time.UTC)
			if err == nil {
				t.Fatal("ParseEvent succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestEventRaw(t *testing.T) {
	toronto, paris := zone(t, "America/Toronto"), zone(t, "Europe/Paris")
	saturday := time.Saturday

	tests := []struct {
		name  string
		event calendartxt.Event
		want  string
	}{
		{
			"every detail",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), End: at(2026, 12, 21, 10, 0),
				Description: "Sync",
				Projects:    []string{"Launch"},
				Contexts:    []string{"office"},
				Location:    "Room 4",
				Geo:         &calendartxt.Geo{Latitude: 45.5, Longitude: -73.6},
				URL:         "https://example.com",
				Notes:       "a\r\nb",
				Attachments: []string{"a.pdf", "b c.pdf"},
				Organizer:   calendartxt.Person{Name: "Jane", Email: "jane@example.com"},
				Attendees: []calendartxt.Attendee{{
					Person:   calendartxt.Person{Email: "bob"},
					Response: calendartxt.Declined,
					Role:     calendartxt.Chair,
				}},
				Status:     calendartxt.Confirmed,
				Visibility: calendartxt.Public,
				Free:       true,
				Priority:   5,
				Reminders:  []time.Duration{0, 90 * time.Minute, -time.Hour},
				ID:         "sync",
				Replaces:   date(2026, 12, 20),
				Tags:       map[string]string{"color": "red", "alt": "a:b"},
			},
			`2026-12-21 09:00-10:00 Sync +Launch @office loc:"Room 4" geo:45.5,-73.6 url:https://example.com` +
				` status:confirmed visibility:public show:free pri:5 remind:0m,1h30m,-1h` +
				` organizer:"Jane <jane@example.com>" with:<bob>;declined;chair attach:a.pdf attach:"b c.pdf"` +
				` notes:"a\nb" id:sync replaces:2026-12-20 alt:"a:b" color:red`,
		},
		{
			"times are converted to the time zone",
			calendartxt.Event{
				Start: at(2027, 3, 1, 23, 30), End: at(2027, 3, 2, 6, 45),
				TimeZone: "America/Toronto", EndTimeZone: "Europe/Paris", Description: "Fly",
			},
			"2027-03-01 18:30-07:45 Fly tz:America/Toronto endtz:Europe/Paris",
		},
		{
			"end is written in the zone of the start",
			calendartxt.Event{
				Start:       time.Date(2027, 3, 1, 9, 0, 0, 0, toronto),
				End:         time.Date(2027, 3, 1, 16, 0, 0, 0, paris),
				Description: "Call",
			},
			"2027-03-01 09:00-10:00 Call",
		},
		{
			"a day or more",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), End: at(2026, 12, 22, 9, 0).Add(time.Second), Description: "Trip",
			},
			"2026-12-21 09:00..2026-12-22 09:00:01 Trip",
		},
		{
			"several days",
			calendartxt.Event{
				Start: date(2026, 12, 21), End: date(2026, 12, 22), AllDay: true, Description: "Trip",
				Also: []time.Time{date(2027, 1, 1)},
			},
			"2026-12-21..2026-12-22 Trip also:2027-01-01",
		},
		{
			"rule",
			calendartxt.Event{
				Start: at(2026, 12, 21, 9, 0), Description: "A",
				Repeat: &calendartxt.Repeat{
					Unit: calendartxt.Month, Interval: 2, Count: 3,
					Weekdays:  []calendartxt.Weekday{{N: -1, Day: time.Friday}},
					MonthDays: []int{-1},
					Months:    []time.Month{time.May},
					Positions: []int{1},
					WeekStart: &saturday,
				},
				Also:   []time.Time{at(2026, 12, 22, 9, 0), at(2026, 12, 23, 10, 0)},
				Except: []time.Time{date(2026, 12, 24)},
			},
			"2026-12-21 09:00 A every:2months on:-1fri monthday:-1 month:may pos:1 weekstart:sat count:3" +
				" also:2026-12-22,2026-12-23T10:00 except:2026-12-24",
		},
		{
			"weekdays",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "A",
				Repeat: &calendartxt.Repeat{
					Unit: calendartxt.Week, Weekdays: []calendartxt.Weekday{{Day: time.Monday}},
					Until: date(2027, 1, 1),
				},
			},
			"2026-12-21 A every:mon until:2027-01-01",
		},
		{
			"plain rule",
			calendartxt.Event{
				Start: date(2026, 12, 21), AllDay: true, Description: "A",
				Repeat: &calendartxt.Repeat{Unit: calendartxt.Year},
			},
			"2026-12-21 A every:year",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.event.Raw(); got != tt.want {
				t.Errorf("Raw()\n got %s\nwant %s", got, tt.want)
			}
			if err := calendartxt.Write(&bytes.Buffer{}, []calendartxt.Event{tt.event}); err != nil {
				t.Errorf("Write: %v", err)
			}
		})
	}
}

func TestEventRawAfterEdit(t *testing.T) {
	tests := []struct {
		name string
		line string
		edit func(*calendartxt.Event)
		want string
	}{
		{
			"no edit",
			"2026-12-21  09:00:00  Meet  @bob about +Launch every:1week",
			func(*calendartxt.Event) {},
			"2026-12-21  09:00:00  Meet  @bob about +Launch every:1week",
		},
		{
			"rescheduling keeps the wording",
			"2026-12-21 09:00 Meet  @bob about +Launch",
			func(e *calendartxt.Event) { e.Start = at(2026, 12, 22, 10, 0) },
			"2026-12-22 10:00 Meet  @bob about +Launch",
		},
		{
			"changing the text keeps the time",
			"2026-12-21 09:00:00 Meet @bob about +Launch",
			func(e *calendartxt.Event) { e.Location = "Room 4" },
			`2026-12-21 09:00:00 Meet @bob about +Launch loc:"Room 4"`,
		},
		{
			"changing an attribute keeps other words in place",
			`2026-12-21 Meet @bob loc:"Room 4" about +Launch remind:1d remind:2h`,
			func(e *calendartxt.Event) { e.Location, e.Reminders = "Cafe", nil },
			"2026-12-21 Meet @bob loc:Cafe about +Launch",
		},
		{
			"changing the description",
			"2026-12-21 Meet @bob about +Launch every:1week",
			func(e *calendartxt.Event) { e.Description = "Call" },
			"2026-12-21 Call @bob +Launch every:1week",
		},
		{
			"skipping an occurrence",
			"2026-12-21 Meet @bob every:week except:2026-12-28 about +Launch",
			func(e *calendartxt.Event) { e.Except = append(e.Except, date(2027, 1, 4)) },
			"2026-12-21 Meet @bob every:week except:2026-12-28,2027-01-04 about +Launch",
		},
		{
			"changing the time zone keeps the instant",
			"2026-12-21 09:00 Call tz:UTC",
			func(e *calendartxt.Event) { e.TimeZone = "America/Toronto" },
			"2026-12-21 04:00 Call tz:America/Toronto",
		},
		{
			"changing the time keeps extra occurrences",
			"2026-12-21 09:00 Call also:2026-12-23",
			func(e *calendartxt.Event) { e.Start = at(2026, 12, 21, 10, 0) },
			"2026-12-21 10:00 Call also:2026-12-23T09:00",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := parse(t, tt.line)
			tt.edit(&e)
			if got := e.Raw(); got != tt.want {
				t.Errorf("Raw() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEventSummary(t *testing.T) {
	e := parse(t, `2026-12-21 09:00 Meet @bob loc:"Room 4" about  +Launch due:soon`)
	if got, want := e.Summary(), "Meet @bob about +Launch"; got != want {
		t.Errorf("Summary() = %q, want %q", got, want)
	}
	e.Description = "Call"
	if got, want := e.Summary(), "Call +Launch @bob"; got != want {
		t.Errorf("Summary() after edit = %q, want %q", got, want)
	}
}

func TestParseWriteFiles(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		want       string
		wantEvents int
	}{
		{"unchanged", "calendar.txt", "calendar.txt", 9},
		{"blank lines and CRLF", "blank_lines.txt", "blank_lines.golden", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := os.Open(filepath.Join("testdata", tt.input))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			want, err := os.ReadFile(filepath.Join("testdata", tt.want))
			if err != nil {
				t.Fatal(err)
			}

			events, err := calendartxt.Parse(f, time.UTC)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(events) != tt.wantEvents {
				t.Errorf("Parse returned %d events, want %d", len(events), tt.wantEvents)
			}

			var got bytes.Buffer
			if err := calendartxt.Write(&got, events); err != nil {
				t.Fatalf("Write: %v", err)
			}
			if got.String() != string(want) {
				t.Errorf("Write output\n got %q\nwant %q", got.String(), want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	want := errors.New("read failed")
	if _, err := calendartxt.Parse(iotest.ErrReader(want), time.UTC); !errors.Is(err, want) {
		t.Errorf("Parse error = %v, want %v", err, want)
	}

	_, err := calendartxt.Parse(strings.NewReader("2026-12-21 A\n\noops\n"), time.UTC)
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("Parse error = %v, want one for line 3", err)
	}
}

func TestWriteInvalid(t *testing.T) {
	event := func(edit func(*calendartxt.Event)) calendartxt.Event {
		e := calendartxt.Event{Start: at(2026, 12, 21, 9, 0), Description: "A"}
		edit(&e)
		return e
	}
	tests := []struct {
		name    string
		event   calendartxt.Event
		wantErr string
	}{
		{"zero value", calendartxt.Event{}, "no start"},
		{"no text", event(func(e *calendartxt.Event) { e.Description = "" }), "no text"},
		{"end before start", event(func(e *calendartxt.Event) { e.End = date(2026, 1, 1) }), "ends before"},
		{"project", event(func(e *calendartxt.Event) { e.Projects = []string{"a b"} }), "invalid project"},
		{"context", event(func(e *calendartxt.Event) { e.Contexts = []string{""} }), "invalid context"},
		{"tag key", event(func(e *calendartxt.Event) { e.Tags = map[string]string{"1": "a"} }), "invalid tag"},
		{"empty tag", event(func(e *calendartxt.Event) { e.Tags = map[string]string{"a": ""} }), "invalid tag"},
		{"tag with a field", event(func(e *calendartxt.Event) { e.Tags = map[string]string{"loc": "a"} }), "field of its own"},
		{"attachment", event(func(e *calendartxt.Event) { e.Attachments = []string{""} }), "empty attachment"},
		{"attendee", event(func(e *calendartxt.Event) { e.Attendees = make([]calendartxt.Attendee, 1) }), "no name or email"},
		{"status", event(func(e *calendartxt.Event) { e.Status = "done" }), "invalid status"},
		{"priority", event(func(e *calendartxt.Event) { e.Priority = -1 }), "pri:"},
		{"time zone", event(func(e *calendartxt.Event) { e.TimeZone = "Nowhere" }), "unknown time zone"},
		{"end time zone", event(func(e *calendartxt.Event) {
			e.End, e.EndTimeZone = e.Start, "Nowhere"
		}), "unknown time zone"},
		{"repeat unit", event(func(e *calendartxt.Event) { e.Repeat = &calendartxt.Repeat{} }), "invalid every"},
		{"repeat month", event(func(e *calendartxt.Event) {
			e.Repeat = &calendartxt.Repeat{Unit: calendartxt.Year, Months: []time.Month{13}}
		}), "invalid month"},
		{"attribute in description", event(func(e *calendartxt.Event) { e.Description = "A loc:here" }), "field of its own"},
		{"unfinished attribute in description", event(func(e *calendartxt.Event) { e.Description = `A loc:"here` }), "quoted"},
		{"unfinished quote in description", event(func(e *calendartxt.Event) { e.Description = `A say:"hi` }), `:"`},
		{"time in all-day description", calendartxt.Event{
			Start: date(2026, 12, 21), AllDay: true, Description: "10:30 call",
		}, "starts with a time"},
		{"ambiguous person", event(func(e *calendartxt.Event) { e.Organizer.Name = " Bob" }), "read back"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			valid := event(func(*calendartxt.Event) {})
			err := calendartxt.Write(&buf, []calendartxt.Event{valid, tt.event})
			if err == nil {
				t.Fatalf("Write succeeded with %q, want an error", buf.String())
			}
			for _, want := range []string{"event 2", tt.wantErr} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			if buf.Len() != 0 {
				t.Errorf("Write wrote %q before failing", buf.String())
			}
		})
	}
}

// Any valid line must survive parsing and writing unchanged, and must still be
// valid once its text is rewritten.
func FuzzParseEvent(f *testing.F) {
	data, err := os.ReadFile(filepath.Join("testdata", "calendar.txt"))
	if err != nil {
		f.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		f.Add(strings.TrimSpace(line))
	}
	f.Add("2026-12-21 A every:2years on:-1fri monthday:1 yearday:100 month:jan pos:-1 weekstart:sun count:5")
	f.Add("2026-12-21 09:00:01 A also:2026-12-22T10:00 except:2026-12-21 visibility:private pri:1")

	f.Fuzz(func(t *testing.T, line string) {
		if strings.Contains(line, "\n") {
			t.Skip()
		}
		e, err := calendartxt.ParseEvent(line, time.UTC)
		if err != nil {
			t.Skip()
		}
		var buf bytes.Buffer
		if err := calendartxt.Write(&buf, []calendartxt.Event{e}); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if got, want := buf.String(), strings.TrimSpace(line)+"\n"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}

		// These are rejected once edited, as moving them changes their meaning.
		word, _, _ := strings.Cut(e.Description, ":")
		if strings.Contains(e.Description, `:"`) || e.AllDay && word != "" && strings.Trim(word, "0123456789") == "" {
			return
		}
		e.Contexts = append(e.Contexts, "edited")
		if err := calendartxt.Write(&buf, []calendartxt.Event{e}); err != nil {
			t.Errorf("Write after edit: %v", err)
		}
	})
}

const layout = "2006-01-02 15:04"

func starts(events []calendartxt.Event) []string {
	var s []string
	for _, e := range events {
		if e.AllDay {
			s = append(s, e.Start.Format(time.DateOnly))
		} else {
			s = append(s, e.Start.Format(layout))
		}
	}
	return s
}

// Cases marked RFC are taken from the examples in RFC 5545, section 3.8.5.3.
func TestOccurrences(t *testing.T) {
	tests := []struct {
		name     string
		line     string
		from, to time.Time // a wide range if zero
		want     []string
	}{
		{"once", "2026-12-21 A", time.Time{}, time.Time{}, []string{"2026-12-21"}},
		{
			"daily with count", "2026-12-30 A every:day count:3", time.Time{}, time.Time{},
			[]string{"2026-12-30", "2026-12-31", "2027-01-01"},
		},
		{
			"until is inclusive", "2026-12-21 09:00 A every:2days until:2026-12-25", time.Time{}, time.Time{},
			[]string{"2026-12-21 09:00", "2026-12-23 09:00", "2026-12-25 09:00"},
		},
		{
			"weekly in a range", "2026-12-21 A every:week", date(2027, 1, 4), date(2027, 1, 18),
			[]string{"2027-01-04", "2027-01-11"},
		},
		{
			"start that doesn't match counts", "2026-12-21 A every:wed count:3", time.Time{}, time.Time{},
			[]string{"2026-12-21", "2026-12-23", "2026-12-30"},
		},
		{
			"monthly skips short months", "2027-01-31 A every:month count:3", time.Time{}, time.Time{},
			[]string{"2027-01-31", "2027-03-31", "2027-05-31"},
		},
		{
			"last day of the month", "2027-01-31 A every:month monthday:-1 count:3", time.Time{}, time.Time{},
			[]string{"2027-01-31", "2027-02-28", "2027-03-31"},
		},
		{
			"yearly on 29 February", "2024-02-29 A every:year count:2", time.Time{}, time.Time{},
			[]string{"2024-02-29", "2028-02-29"},
		},
		{
			"yearly in given months", "2027-01-15 A every:year month:jan,jul count:3", time.Time{}, time.Time{},
			[]string{"2027-01-15", "2027-07-15", "2028-01-15"},
		},
		{
			"never matches again", "2027-01-30 A every:month month:feb monthday:30", time.Time{}, time.Time{},
			[]string{"2027-01-30"},
		},
		{
			"RFC: last Monday but one", "1997-09-22 A every:month on:-2mon count:6", time.Time{}, time.Time{},
			[]string{"1997-09-22", "1997-10-20", "1997-11-17", "1997-12-22", "1998-01-19", "1998-02-16"},
		},
		{
			"RFC: 20th Monday of the year", "1997-05-19 A every:year on:20mon count:3", time.Time{}, time.Time{},
			[]string{"1997-05-19", "1998-05-18", "1999-05-17"},
		},
		{
			"RFC: every Thursday in March", "1997-03-13 A every:year month:mar on:thu count:5", time.Time{}, time.Time{},
			[]string{"1997-03-13", "1997-03-20", "1997-03-27", "1998-03-05", "1998-03-12"},
		},
		{
			"RFC: Friday the 13th", "1998-02-13 A every:month on:fri monthday:13 count:5", time.Time{}, time.Time{},
			[]string{"1998-02-13", "1998-03-13", "1998-11-13", "1999-08-13", "2000-10-13"},
		},
		{
			"RFC: US election day",
			"1996-11-05 A every:4years month:nov on:tue monthday:2,3,4,5,6,7,8 count:3", time.Time{}, time.Time{},
			[]string{"1996-11-05", "2000-11-07", "2004-11-02"},
		},
		{
			"RFC: days of the year", "1997-01-01 A every:3years yearday:1,100,200 count:10", time.Time{}, time.Time{},
			[]string{
				"1997-01-01", "1997-04-10", "1997-07-19", "2000-01-01", "2000-04-09",
				"2000-07-18", "2003-01-01", "2003-04-10", "2003-07-19", "2006-01-01",
			},
		},
		{
			"RFC: third Tuesday, Wednesday or Thursday",
			"1997-09-04 A every:month on:tue,wed,thu pos:3 count:3", time.Time{}, time.Time{},
			[]string{"1997-09-04", "1997-10-07", "1997-11-06"},
		},
		{
			"RFC: last weekday but one",
			"1997-09-29 A every:month on:mon,tue,wed,thu,fri pos:-2 count:4", time.Time{}, time.Time{},
			[]string{"1997-09-29", "1997-10-30", "1997-11-27", "1997-12-30"},
		},
		{
			"RFC: weeks starting on Monday", "1997-08-05 A every:2weeks on:tue,sun count:4", time.Time{}, time.Time{},
			[]string{"1997-08-05", "1997-08-10", "1997-08-19", "1997-08-24"},
		},
		{
			"RFC: weeks starting on Sunday",
			"1997-08-05 A every:2weeks on:tue,sun weekstart:sun count:4", time.Time{}, time.Time{},
			[]string{"1997-08-05", "1997-08-17", "1997-08-19", "1997-08-31"},
		},
		{
			"extra and skipped dates",
			"2026-12-21 09:00 A every:day count:3 except:2026-12-22 also:2026-12-30,2026-12-20,2026-12-21,2026-12-21T15:00",
			time.Time{}, time.Time{},
			[]string{"2026-12-20 09:00", "2026-12-21 09:00", "2026-12-21 15:00", "2026-12-23 09:00", "2026-12-30 09:00"},
		},
		{
			"clock time is kept over a DST change",
			"2027-03-13 09:00 A every:day count:3 tz:America/Toronto", time.Time{}, time.Time{},
			[]string{"2027-03-13 09:00", "2027-03-14 09:00", "2027-03-15 09:00"},
		},
		{
			"already started", "2026-12-21 09:00-12:00 A", at(2026, 12, 21, 11, 0), at(2026, 12, 21, 11, 30),
			[]string{"2026-12-21 09:00"},
		},
		{"ends as the range starts", "2026-12-21 09:00-12:00 A", at(2026, 12, 21, 12, 0), date(2027, 1, 1), nil},
		{"starts as the range ends", "2026-12-21 09:00 A", date(2026, 1, 1), at(2026, 12, 21, 9, 0), nil},
		{
			"last of several days", "2026-12-21..2026-12-23 A", at(2026, 12, 23, 20, 0), date(2027, 1, 1),
			[]string{"2026-12-21"},
		},
		{"after several days", "2026-12-21..2026-12-23 A", date(2026, 12, 24), date(2027, 1, 1), nil},
		{
			"during a day", "2026-12-21 A", at(2026, 12, 21, 20, 0), date(2027, 1, 1),
			[]string{"2026-12-21"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to := tt.from, tt.to
			if to.IsZero() {
				from, to = date(1990, 1, 1), date(2100, 1, 1)
			}
			got := starts(slices.Collect(parse(t, tt.line).Occurrences(from, to)))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Occurrences of %q\n got %v\nwant %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestOccurrencesStopEarly(t *testing.T) {
	for _, line := range []string{
		"2026-12-21 A every:day",
		"2026-12-21 A every:day also:2026-12-20",
		"2026-12-21 A also:2026-12-22",
	} {
		t.Run(line, func(t *testing.T) {
			for n := 1; n <= 2; n++ {
				i := 0
				for range parse(t, line).Occurrences(date(2026, 1, 1), date(2028, 1, 1)) {
					if i++; i == n {
						break
					}
				}
				if i != n {
					t.Errorf("got %d occurrences, want %d", i, n)
				}
			}
		})
	}
}

func TestOccurrenceFields(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string // the second occurrence
	}{
		{
			"timed",
			"2026-12-31 22:00-02:00 A every:day except:2027-06-01 also:2027-07-01",
			"2027-01-01 22:00-02:00 A",
		},
		{"several days", "2026-12-30..2027-01-02 A every:month", "2027-01-30..2027-02-02 A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slices.Collect(parse(t, tt.line).Occurrences(date(2026, 1, 1), date(2028, 1, 1)))
			if len(got) < 2 {
				t.Fatalf("got %d occurrences, want at least 2", len(got))
			}
			if raw := got[1].Raw(); raw != tt.want {
				t.Errorf("got %q, want %q", raw, tt.want)
			}
		})
	}
}

func TestBetween(t *testing.T) {
	events := []calendartxt.Event{
		parse(t, "2027-01-05 10:30 Sync every:tue id:sync"),
		parse(t, "2027-01-13 14:00 Sync, moved id:sync replaces:2027-01-12"),
		parse(t, "2027-01-12 Rent"),
		parse(t, "2027-01-12 10:30 Unrelated id:other"),
	}
	var found []calendartxt.Event
	var indexes []int
	for _, o := range calendartxt.Between(events, date(2027, 1, 1), date(2027, 1, 20)) {
		found = append(found, o.Event)
		indexes = append(indexes, o.Index)
	}
	got := starts(found)
	want := []string{"2027-01-05 10:30", "2027-01-12", "2027-01-12 10:30", "2027-01-13 14:00", "2027-01-19 10:30"}
	if !slices.Equal(got, want) {
		t.Errorf("Between\n got %v\nwant %v", got, want)
	}
	if want := []int{0, 2, 3, 1, 0}; !slices.Equal(indexes, want) {
		t.Errorf("Between indexes = %v, want %v", indexes, want)
	}
}

func TestUnitString(t *testing.T) {
	tests := []struct {
		unit calendartxt.Unit
		want string
	}{
		{calendartxt.Day, "day"},
		{calendartxt.Year, "year"},
		{0, "Unit(0)"},
	}
	for _, tt := range tests {
		if got := tt.unit.String(); got != tt.want {
			t.Errorf("Unit(%d).String() = %q, want %q", int(tt.unit), got, tt.want)
		}
	}
}
