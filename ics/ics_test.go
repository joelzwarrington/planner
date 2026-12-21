package ics

import (
	"bytes"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
)

func zone(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func lines(events []calendartxt.Event) string {
	var b strings.Builder
	for _, e := range events {
		b.WriteString(e.Raw() + "\n")
	}
	return b.String()
}

func wrap(event string) string {
	return "BEGIN:VCALENDAR\nVERSION:2.0\nBEGIN:VEVENT\nUID:1\n" + event + "\nEND:VEVENT\nEND:VCALENDAR\n"
}

func TestParse(t *testing.T) {
	data, err := os.ReadFile("testdata/mixed.ics")
	if err != nil {
		t.Fatal(err)
	}
	const want = `2026-12-22 09:00-10:00 Lunch, then status: done +Work +Big-Launch loc:"123 Main St, Montreal" geo:45.5017,-73.5673 visibility:private show:free remind:1d30m,-45m organizer:"Jane Doe <jane@example.com>" with:"Doe, Bob <bob@example.com>;maybe;optional" with:al@example.com notes:"Bring:\n- laptop\n- badge" id:single@google.com
2027-01-05 20:30-21:00 Sync every:tue weekstart:sun until:2027-06-29 except:2027-02-02 tz:America/New_York id:sync@outlook.com
2027-01-13 14:00-14:30 Sync, moved tz:America/New_York id:sync@outlook.com replaces:2027-01-12
2026-12-24..2026-12-26 (10:30) train to Montreal id:trip
2026-12-25 Christmas every:year id:one-day
2027-03-01 18:30-07:45 Fly to Paris tz:America/Toronto endtz:Europe/Paris id:flight
2027-03-01 10:00 Call every:month on:-1fri count:3 tz:UTC id:utc-repeat
2027-03-01 10:00 Second breakfast id:odd-zone
`
	wantWarnings := []string{
		"Drink water: hourly repeats aren't supported, left out the event",
		`Second breakfast: unknown time zone "Middle Earth", used local time for DTSTART`,
		"Second breakfast: COMMENT isn't supported, left it out",
		"Buy milk: to-dos aren't supported, left it out",
	}
	for _, input := range []string{
		string(data),
		"\ufeff" + strings.ReplaceAll(string(data), "\n", "\r\n"),
	} {
		events, warnings, err := Parse(strings.NewReader(input), zone(t, "America/Chicago"))
		if err != nil {
			t.Fatal(err)
		}
		got := lines(events)
		if got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
		var messages []string
		for _, w := range warnings {
			messages = append(messages, w.String())
		}
		if !slices.Equal(messages, wantWarnings) {
			t.Errorf("warnings\n%s\nwant\n%s", strings.Join(messages, "\n"), strings.Join(wantWarnings, "\n"))
		}
	}
}

func TestParseEvent(t *testing.T) {
	tests := []struct {
		name, event string
		want        string // empty if it's left out
		warning     string
	}{
		{"no summary", "DTSTART;VALUE=DATE:20270101", "2027-01-01 Untitled id:1", ""},
		{"until before the time of day", "DTSTART:20270101T100000\nRRULE:FREQ=DAILY;UNTIL=20270105T090000\nSUMMARY:A", "2027-01-01 10:00 A every:day until:2027-01-04 id:1", ""},
		{"extra dates", "DTSTART:20270101T100000\nRDATE:20270103T100000,20270104T120000\nSUMMARY:A", "2027-01-01 10:00 A also:2027-01-03,2027-01-04T12:00 id:1", ""},
		{"text that looks like attributes", "DTSTART:20270101T100000\nSUMMARY:loc:url:x said:\"hi there on:mon http://a.b +P @c", `2027-01-01 10:00 loc: url: x said: "hi there on: mon http://a.b +P @c id:1`, ""},
		{"category in the title", "DTSTART;VALUE=DATE:20270101\nSUMMARY:See +Launch\nCATEGORIES:Launch,B\\,C", "2027-01-01 See +Launch +B,C id:1", ""},
		{"end before start", "DTSTART:20270101T100000\nDTEND:20270101T090000\nSUMMARY:A", "2027-01-01 10:00 A id:1", "ends before it starts"},
		{"inline attachment", "DTSTART;VALUE=DATE:20270101\nSUMMARY:A\nATTACH;ENCODING=BASE64;VALUE=BINARY:AAAA\nATTACH:https://a.b/c", "2027-01-01 A attach:https://a.b/c id:1", "attachments inside the file"},
		{"no start", "SUMMARY:A", "", "no start"},
		{"bad start", "DTSTART:soon\nSUMMARY:A", "", "invalid date or time"},
		{"week numbers", "DTSTART;VALUE=DATE:20270101\nRRULE:FREQ=YEARLY;BYWEEKNO=3\nSUMMARY:A", "", "BYWEEKNO"},
		{"invalid rule", "DTSTART;VALUE=DATE:20270101\nRRULE:FREQ=WEEKLY;BYMONTHDAY=3\nSUMMARY:A", "", "left out the event"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, warnings, err := Parse(strings.NewReader(wrap(tt.event)), time.UTC)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSuffix(lines(events), "\n"); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if tt.warning == "" && len(warnings) > 0 || tt.warning != "" &&
				(len(warnings) != 1 || !strings.Contains(warnings[0].Problem, tt.warning)) {
				t.Errorf("warnings = %v, want %q", warnings, tt.warning)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	for _, input := range []string{"", "hello", "BEGIN:VEVENT\nEND:VEVENT\n", "BEGIN:VCALENDAR\nBEGIN:VEVENT\n"} {
		if _, _, err := Parse(strings.NewReader(input), time.UTC); err == nil {
			t.Errorf("Parse(%q) got no error", input)
		}
	}
}

func parseLines(t testing.TB, text string, loc *time.Location) []calendartxt.Event {
	t.Helper()
	events, err := calendartxt.Parse(strings.NewReader(text), loc)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func TestRoundTrip(t *testing.T) {
	const text = `2026-12-21 17:00 Jogging id:jog
2026-12-21 09:00-12:00 Review with @maria about +Launch loc:"Room 4, 2nd floor" id:review
2026-12-24..2026-12-26 Christmas +Family geo:45.5017,-73.5673 id:xmas
2026-12-31 22:00-02:00 New Year's; party show:free remind:1d,2h,-5m,0m id:ny
2027-01-05 10:30-11:00 Team sync every:tue until:2027-06-30 except:2027-02-02 tz:America/Toronto id:team
2027-02-09 14:00-14:30 Team sync, moved tz:America/Toronto id:team replaces:2027-02-09
2027-01-05 23:30 Late every:day until:2027-01-09 id:late
2027-01-06 20:00 Late also id:late replaces:2027-01-06
2027-01-29 Pay rent every:month on:-1fri id:rent
2027-10-11 Thanksgiving every:year on:2mon month:oct id:thanks
2026-12-21 A every:2years on:mon,tue monthday:1,-1 yearday:100 month:jan pos:-1 weekstart:sun count:5 id:rule
2027-03-01 18:30-07:45 Fly to Paris tz:America/Vancouver endtz:Europe/Paris status:confirmed id:fly
2027-03-10 13:00-14:00 Interview url:https://example.com/a,b status:tentative visibility:confidential pri:1 organizer:"Jane Doe <jane@example.com>" with:"Bob <bob@example.com>;accepted;optional" with:Carol attach:agenda.pdf notes:"Bring:\n- laptop\n- \"the\" \\n badge" id:"an id" color:red room:"4 b"
2027-04-01 08:00 Extra also:2027-04-03,2027-04-05T09:00 except:2027-04-05 id:extra
`
	loc := zone(t, "America/Chicago")
	var buf bytes.Buffer
	if err := Write(&buf, parseLines(t, text, loc)); err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(buf.String(), "\r\n") {
		if len(line) > 75 {
			t.Errorf("line is longer than 75 bytes: %s", line)
		}
	}
	events, warnings, err := Parse(&buf, loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings = %v", warnings)
	}
	if got := lines(events); got != text {
		t.Errorf("got\n%s\nwant\n%s", got, text)
	}
}

func TestWrite(t *testing.T) {
	const text = `2027-01-05 10:30-11:00 Team sync +Launch every:tue until:2027-06-30 except:2027-02-02 remind:1h30m id:sync
2027-01-13 09:00 Moved id:sync replaces:2027-01-12
2027-01-01..2027-01-02 Trip id:trip
`
	var buf bytes.Buffer
	if err := Write(&buf, parseLines(t, text, zone(t, "America/Phoenix"))); err != nil {
		t.Fatal(err)
	}
	got := regexp.MustCompile(`DTSTAMP:\d{8}T\d{6}Z`).ReplaceAllString(buf.String(), "DTSTAMP:NOW")
	const want = `BEGIN:VCALENDAR
PRODID:-//joelw.dev//planner//EN
VERSION:2.0
BEGIN:VTIMEZONE
TZID:America/Phoenix
BEGIN:STANDARD
DTSTART:19680321T020000
TZNAME:MST
TZOFFSETFROM:-0700
TZOFFSETTO:-0700
END:STANDARD
END:VTIMEZONE
BEGIN:VEVENT
CATEGORIES:Launch
DTEND;TZID=America/Phoenix:20270105T110000
DTSTAMP:NOW
DTSTART;TZID=America/Phoenix:20270105T103000
EXDATE;TZID=America/Phoenix:20270202T103000
RRULE:FREQ=WEEKLY;UNTIL=20270701T065959Z;BYDAY=TU
SUMMARY:Team sync +Launch
UID:sync
BEGIN:VALARM
ACTION:DISPLAY
DESCRIPTION:Team sync +Launch
TRIGGER:-PT1H30M
END:VALARM
END:VEVENT
BEGIN:VEVENT
DTSTAMP:NOW
DTSTART;TZID=America/Phoenix:20270113T090000
RECURRENCE-ID;TZID=America/Phoenix:20270112T103000
SUMMARY:Moved
UID:sync
END:VEVENT
BEGIN:VEVENT
DTEND;VALUE=DATE:20270103
DTSTAMP:NOW
DTSTART;VALUE=DATE:20270101
SUMMARY:Trip
UID:trip
END:VEVENT
END:VCALENDAR
`
	// When Phoenix last changed its clocks depends on the zone database.
	normalize := regexp.MustCompile(`(BEGIN:STANDARD\n)DTSTART:.*\n(TZNAME:MST\n)TZOFFSETFROM:.*\n`)
	clean := func(s string) string {
		return normalize.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "$1$2")
	}
	if clean(got) != clean(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWriteTimezoneChanges(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, parseLines(t, "2027-01-05 10:30 A tz:America/Toronto\n", time.UTC)); err != nil {
		t.Fatal(err)
	}
	const want = "BEGIN:DAYLIGHT\r\nDTSTART:20270314T020000\r\nTZNAME:EDT\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20271107T020000\r\nTZNAME:EST\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nEND:STANDARD\r\n"
	if !strings.Contains(buf.String(), want) {
		t.Errorf("got\n%s\nwant it to contain\n%s", buf.String(), want)
	}
}

func TestWriteUIDs(t *testing.T) {
	uids := func(text string) []string {
		var buf bytes.Buffer
		if err := Write(&buf, parseLines(t, text, time.UTC)); err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`UID:\S+`).FindAllString(buf.String(), -1)
	}
	got := uids("2027-01-01 A\n2027-01-01 A\n2027-01-01 B\n")
	if len(got) != 3 || got[0] == got[1] || got[1] == got[2] {
		t.Errorf("UIDs aren't different: %v", got)
	}
	if again := uids("2027-01-01 B\n2027-01-01 A\n"); again[0] != got[2] || again[1] != got[0] {
		t.Errorf("UIDs changed from %v to %v", got, again)
	}
}

func TestWriteInvalid(t *testing.T) {
	for name, events := range map[string][]calendartxt.Event{
		"no start":     {{Description: "A"}},
		"duplicate id": parseLines(t, "2027-01-01 A id:x\n2027-01-02 B id:x\n", time.UTC),
	} {
		var buf bytes.Buffer
		if err := Write(&buf, events); err == nil || buf.Len() > 0 {
			t.Errorf("%s: got error %v and wrote %q", name, err, buf.String())
		}
	}
}

func TestWriteEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, nil); err != nil {
		t.Fatal(err)
	}
	events, warnings, err := Parse(&buf, time.UTC)
	if len(events) > 0 || len(warnings) > 0 || err != nil {
		t.Errorf("got %v, %v, %v", events, warnings, err)
	}
}

func TestLocalZone(t *testing.T) {
	t.Setenv("TZ", "Europe/Paris")
	if got := zoneName(time.Local); got != "Europe/Paris" {
		t.Errorf("zoneName(Local) = %q with TZ set", got)
	}
}

func TestWindowsZones(t *testing.T) {
	for windows, name := range windowsZones {
		if _, ok := loadZone(name); !ok {
			t.Errorf("%s: unknown zone %q", windows, name)
		}
	}
}

// FuzzParse checks that events from any file can be saved and written again.
func FuzzParse(f *testing.F) {
	data, err := os.ReadFile("testdata/mixed.ics")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(string(data))
	f.Add(wrap("DTSTART:20270101T100000\nRDATE:20270103T100000\nSUMMARY:a:\"b +c\nCATEGORIES:x\nX-CALENDARTXT-TAG:a:b"))
	f.Fuzz(func(t *testing.T, input string) {
		// A hang would otherwise go unnoticed until the fuzzer's time is up.
		defer time.AfterFunc(5*time.Second, func() { panic("too slow") }).Stop()
		events, _, err := Parse(strings.NewReader(input), time.UTC)
		if err != nil {
			return
		}
		var buf bytes.Buffer
		if err := calendartxt.Write(&buf, events); err != nil {
			t.Fatalf("calendartxt.Write: %v", err)
		}
		if _, err := calendartxt.Parse(&buf, time.UTC); err != nil {
			t.Fatalf("calendartxt.Parse: %v", err)
		}
		buf.Reset()
		if err := Write(&buf, events); err != nil {
			if strings.Contains(err.Error(), "same id") {
				return
			}
			t.Fatalf("Write: %v", err)
		}
		again, _, err := Parse(&buf, time.UTC)
		if err != nil || len(again) != len(events) {
			t.Fatalf("read back %d events of %d: %v", len(again), len(events), err)
		}
	})
}
