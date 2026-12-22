package planner

import (
	"errors"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
)

func mustParseEvent(t *testing.T, line string) calendartxt.Event {
	t.Helper()
	e, err := calendartxt.ParseEvent(line, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRewriteEvent(t *testing.T) {
	const sync = `2027-01-05 10:30-11:00 Team sync +Launch @office k:v loc:"Room 1" every:tue until:2027-06-30 url:https://example.com id:a except:2027-02-02 notes:"a\nb"`
	for _, test := range []struct {
		name, line, want string
		change           func(*EventInput)
		err              string
	}{
		{"nothing", sync, sync, func(in *EventInput) {}, ""},
		{
			"text", sync, `2027-01-05 10:30-11:00 +Launch weekly sync loc:"Room 1" url:https://example.com every:tue until:2027-06-30 except:2027-02-02 notes:"a\nb" id:a`,
			func(in *EventInput) { in.Text = "+Launch  weekly sync" }, "",
		},
		{
			"times are literal", "2027-01-05 10:30-11:00 Sync tz:America/Toronto", "2027-01-05 10:00-11:00 Sync tz:America/Toronto",
			func(in *EventInput) { in.Start = "2027-01-05 10:00" }, "",
		},
		{"no end", "2027-01-05 10:30-11:00 Sync", "2027-01-05 10:30 Sync", func(in *EventInput) { in.End = "" }, ""},
		{"all day", "2027-01-05 10:30-11:00 Sync", "2027-01-05 Sync", func(in *EventInput) { in.Start, in.End = "2027-01-05", "" }, ""},
		{"until kept", "2027-01-05 A every:tue until:2027-06-30", "2027-01-05 A every:day until:2027-06-30", func(in *EventInput) { in.Every = "day" }, ""},
		{"stop repeating", "2027-01-05 A every:tue until:2027-06-30", "2027-01-05 A", func(in *EventInput) { in.Every, in.Until = "", "" }, ""},
		{"attribute", "2027-01-05 A", "", func(in *EventInput) { in.Text = "A url:https://example.com" }, "attributes"},
		{"empty", "2027-01-05 A", "", func(in *EventInput) { in.Text = " " }, "empty"},
		{"bad end", "2027-01-05 10:30 A", "", func(in *EventInput) { in.End = "2027-01-04 10:00" }, "ends before"},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := mustParseEvent(t, test.line)
			in := InputOf(e)
			test.change(&in)
			err := RewriteEvent(&e, in)
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Errorf("got error %v, want %q", err, test.err)
				}
				test.want = test.line
			} else if err != nil {
				t.Fatal(err)
			}
			// The order of attributes doesn't matter.
			if got, want := InputOf(e), InputOf(mustParseEvent(t, test.want)); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			if got := e.Raw(); len(got) != len(test.want) {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}

func TestInputOf(t *testing.T) {
	e := mustParseEvent(t, `2027-01-29 09:00..2027-01-30 17:00 Rent +Home k:v every:month on:-1fri until:2027-12-31 status:tentative id:a`)
	want := EventInput{Text: "Rent +Home k:v", Start: "2027-01-29 09:00", End: "2027-01-30 17:00", Every: "month on:-1fri", Until: "2027-12-31"}
	if got := InputOf(e); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestMoveEnd(t *testing.T) {
	for _, test := range [][4]string{
		{"2027-01-05 10:30", "11:00", "2027-01-06 14:00", "14:30"},
		{"2027-01-05 10:30", "11:00", "2027-01-05 23:45", "00:15"},
		{"2027-01-05", "2027-01-07", "2027-02-01", "2027-02-03"},
		{"2027-01-05 10:30", "", "2027-01-06", ""},
		{"2027-01-05 10:30", "11:00", "2027-01-06", ""},
	} {
		if got, ok := MoveEnd(test[0], test[1], test[2]); !ok || got != test[3] {
			t.Errorf("%v: got %q, %v", test, got, ok)
		}
	}
	if _, ok := MoveEnd("2027-01-05", "", "soon"); ok {
		t.Error("moved to an invalid start")
	}
}

func TestUpdateEvent(t *testing.T) {
	t.Chdir(t.TempDir())
	const file = "2027-01-05 A every:tue id:a\n2027-01-13 A id:a replaces:2027-01-12\n2027-01-20 A id:a replaces:2027-01-19\n"
	writeFile(t, EventsFile, file)
	rename := func(e *calendartxt.Event) error { return EditEvent(e, EventFields{Location: new("Here")}) }
	// Those that replace an occurrence have the same ID.
	if _, err := UpdateEvent(mustParseEvent(t, "2027-01-20 A id:a replaces:2027-01-19"), rename); err != nil {
		t.Fatal(err)
	}
	checkFile(t, EventsFile, strings.Replace(file, "replaces:2027-01-19", "replaces:2027-01-19 loc:Here", 1))
	if _, err := UpdateEvent(mustParseEvent(t, "2027-01-05 Old every:tue id:a"), rename); !errors.Is(err, ErrItemChanged) {
		t.Errorf("got error %v, want ErrItemChanged", err)
	}
	if _, err := UpdateEvent(mustParseEvent(t, "2027-01-21 A id:a replaces:2027-01-19"), rename); !errors.Is(err, ErrItemChanged) {
		t.Errorf("got error %v for a changed replacement", err)
	}
}

func TestDeleteEvent(t *testing.T) {
	t.Chdir(t.TempDir())
	const series, moved, other = "2027-01-05 A every:tue id:a", "2027-01-13 A id:a replaces:2027-01-12", "2027-01-06 B id:b"
	for _, test := range []struct{ name, seen, want string }{
		{"series", series, other + "\n"},
		{"replacement", moved, series + " except:2027-01-12\n" + other + "\n"},
		{"single", other, series + "\n" + moved + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			writeFile(t, EventsFile, series+"\n"+moved+"\n"+other+"\n")
			if err := DeleteEvent(mustParseEvent(t, test.seen)); err != nil {
				t.Fatal(err)
			}
			checkFile(t, EventsFile, test.want)
		})
	}
}
