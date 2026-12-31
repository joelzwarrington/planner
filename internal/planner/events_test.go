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

func TestRepeatRule(t *testing.T) {
	for line, want := range map[string]string{
		"2027-01-05 Once": "",
		"2027-01-29 09:00 Rent +Home every:month on:-1fri until:2027-12-31 status:tentative id:a": "month on:-1fri",
		"2027-01-05 Sync every:2weeks count:5":                                                    "2weeks",
	} {
		if got := RepeatRule(mustParseEvent(t, line)); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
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
