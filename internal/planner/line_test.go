package planner

import (
	"errors"
	"strings"
	"testing"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// cut returns a line without the "|" that says where its cursor is.
func cut(t *testing.T, s string) (line string, cursor int) {
	t.Helper()
	before, after, ok := strings.Cut(s, "|")
	if !ok {
		t.Fatalf("%q has no cursor", s)
	}
	return before + after, len(before)
}

func withCursor(line string, cursor int) string { return line[:cursor] + "|" + line[cursor:] }

func fieldOf(t *testing.T, f LineFormat, key string) LineField {
	t.Helper()
	for _, field := range f.Fields {
		if field.Key == key {
			return field
		}
	}
	t.Fatalf("no field %q", key)
	return LineField{}
}

func TestDescribe(t *testing.T) {
	task, event := TaskLine(), EventLine(calendartxt.Event{})
	tests := []struct {
		format     LineFormat
		line, want string // or part of the error
	}{
		{task, "(B) Call Mom @phone due:2026-12-22", "ok · pri B · due 2026-12-22 · 1 @context"},
		{task, "x 2026-12-02 Call +A +B", "ok · completed · 2 +projects"},
		{task, "", "can't be empty"},
		{task, "(B) ", "can't be empty"},
		{task, "Call due:", "due: can't be empty"},
		{task, "Call due:2026-12-2", "invalid date"},
		{event, "2026-12-24 09:00-10:00 Sync +Launch every:mon,tue,wed,thu,fri", "ok · Thu 2026-12-24 · 09:00-10:00 · every weekday · 1 +project"},
		{event, "2026-12-24 Rent every:month on:-1fri until:2027-12-31", "ok · Thu 2026-12-24 · all day · every month on:-1fri · until 2027-12-31"},
		{event, "2026-12-24 09:00 ", "can't be empty"},
		{event, "Party", "invalid date"},
		{event, `2026-12-24 Party loc:""`, "loc"},
		{event, "2026-12-24 Party until:2027-12-31", "until"},
		{event, "2026-12-24 Party every:week until:2026-12-01", "before the event starts"},
	}
	for _, test := range tests {
		got, err := test.format.Describe(test.line)
		if err != nil {
			got = err.Error()
		}
		if got != test.want && (err == nil || !strings.Contains(got, test.want)) {
			t.Errorf("%q: got %q, want %q", test.line, got, test.want)
		}
	}
	if _, err := event.Describe("2026-12-24 "); !errors.Is(err, ErrEmpty) {
		t.Errorf("without text: got %v", err)
	}
	for _, f := range []LineFormat{task, event} {
		if _, err := f.Describe(f.Example); err != nil {
			t.Errorf("example: %v", err)
		}
	}
}

func TestSlotAt(t *testing.T) {
	task, event := TaskLine(), EventLine(calendartxt.Event{})
	tests := []struct {
		format           LineFormat
		line, key, value string
	}{
		{task, "Call due:|", "due", ""},
		{task, "Call due:2026|-12", "due", "2026-12"},
		{task, "Call due:some|", "", ""},
		{task, "Call d|ue:2026-12-24", "", ""},
		{task, "Call +Fa|", "+", "Fa"},
		{task, "Call |+Fa", "", ""},
		{task, "Call a+b|", "", ""},
		{task, "(|", "(", ""},
		{task, "(B|) Call", "(", "B"},
		{task, "x (B|) Call", "(", "B"},
		{task, "Call (b|", "", ""},
		{event, "2026-12-24| Party", "start", "2026-12-24"},
		{event, "2026-12-24..2026-12-26| Party", "", ""},
		{event, "20|", "start", "20"},
		{event, "Par|ty", "", ""},
		{event, "2026-12-24 Party 20|", "", ""},
		{event, "2026-12-24 Party every:we|", "every", "we"},
		{event, `2026-12-24 Party loc:"a +b|"`, "", ""},
	}
	for _, test := range tests {
		line, cursor := cut(t, test.line)
		slot, ok := test.format.SlotAt(line, cursor)
		if ok != (test.key != "") || ok && (slot.Field.Key != test.key || line[slot.ValueStart:slot.ValueEnd] != test.value) {
			t.Errorf("%q: got %q at %+v, %v", test.line, slot.Field.Key, slot, ok)
		}
	}
	replacement := EventLine(calendartxt.Event{Replaces: Today()})
	if _, ok := replacement.SlotAt("2026-12-24 A every:", 19); ok {
		t.Error("a single occurrence can repeat")
	}
}

func TestAddField(t *testing.T) {
	task, event := TaskLine(), EventLine(calendartxt.Event{})
	today := FormatDate(Today())
	tests := []struct {
		format          LineFormat
		line, key, want string // with "/" to replace
	}{
		{task, "Call / Mom", "due", "Call due:| Mom"},
		{task, "Call /", "due", "Call due:|"},
		{task, "Call / due:2026-12-24 Mom", "due", "Call due:2026-12-24| Mom"},
		{task, "Call /", KeyPriority, "(|) Call "},
		{task, "/", KeyPriority, "(|) "},
		{task, "(B) Call /", KeyPriority, "(B|) Call "},
		{task, "x 2026-12-02 Call /", KeyPriority, "x (|) 2026-12-02 Call "},
		{task, "Call +A /", KeyProject, "Call +A +|"},
		{event, "2026-12-24 Party / @home", "loc", `2026-12-24 Party loc:"|" @home`},
		{event, `2026-12-24 Party loc:"Room 4" /`, "loc", `2026-12-24 Party loc:"Room 4|" `},
		{event, "Party /", KeyStart, today + "| Party "},
		{event, "2026-12-24..2026-12-26 Party /", KeyStart, "2026-12-24|..2026-12-26 Party "},
		{event, "2026-12-24 Party remind:1h /", "remind", "2026-12-24 Party remind:1h remind:|"},
	}
	for _, test := range tests {
		start := strings.LastIndex(test.line, "/")
		line, cursor := test.format.Add(test.line, start, start+1, fieldOf(t, test.format, test.key))
		if got := withCursor(line, cursor); got != test.want {
			t.Errorf("%q with %s: got %q, want %q", test.line, test.key, got, test.want)
		}
	}
}

func TestSetField(t *testing.T) {
	task, event := TaskLine(), EventLine(calendartxt.Event{})
	tests := []struct {
		format            LineFormat
		line, value, want string
	}{
		{task, "Call due:| Mom", "2026-12-24", "Call due:2026-12-24 |Mom"},
		{task, "Call due:|", "2026-12-24", "Call due:2026-12-24 |"},
		{task, "Call due:2026-12-01 Mom due:|", "2026-12-24", "Call Mom due:2026-12-24 |"},
		{task, "Call due:| Mom due:2026-12-01", "2026-12-24", "Call due:2026-12-24 |Mom "},
		{task, "Call due:2026-12-01| Mom", "", "Call |Mom"},
		{task, "due:2026-12-01 due:2026-12-02|", "", "|"},
		{task, "(b| Call", "B", "(B) |Call"},
		{task, "(B|) Call", "", "|Call"},
		{task, "Call +Fa| @phone", "Family", "Call +Family |@phone"},
		{task, "Call +A +B|", "C", "Call +A +C |"},
		{event, "2026-12-24| 09:00-10:00 A", "2026-12-31", "2026-12-31 |09:00-10:00 A"},
		{event, "2026-12-30|..2027-01-02 A", "2026-12-24", "2026-12-24..2026-12-27 |A"},
		{event, "2026-12-24| 22:00..2026-12-25 02:00 A", "2027-01-01", "2027-01-01 |22:00..2027-01-02 02:00 A"},
		{event, "20| A", "2026-12-24", "2026-12-24 |A"},
		{event, "2026-12-24 A every:month| on:-1fri until:2027-12-31", "week", "2026-12-24 A every:week |until:2027-12-31"},
		{event, "2026-12-24 A every:month| on:-1fri until:2027-12-31 @b", "", "2026-12-24 A |@b"},
		{event, "2026-12-24 A every:day count:3 until:|", "2027-12-31", "2026-12-24 A every:day until:2027-12-31 |"},
		{event, "2026-12-24 A remind:1d remind:|", "1h", "2026-12-24 A remind:1d remind:1h |"},
	}
	for _, test := range tests {
		line, cursor := cut(t, test.line)
		slot, ok := test.format.SlotAt(line, cursor)
		if !ok {
			t.Errorf("%q: no field", test.line)
			continue
		}
		if got := withCursor(test.format.Set(line, slot, test.value)); got != test.want {
			t.Errorf("%q to %q: got %q, want %q", test.line, test.value, got, test.want)
		}
	}
}

func TestSetTaskText(t *testing.T) {
	task := todotxt.ParseTask("Old id:1")
	if err := SetTaskText(&task, "(A) New due:tomorrow id:2"); err != nil {
		t.Fatal(err)
	}
	want := "(A) New due:" + FormatDate(Today().AddDate(0, 0, 1)) + " id:1"
	if got := task.Raw(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, text := range []string{" \n", "(A)", "x 2026-12-01 ", "A due:someday"} {
		if err := SetTaskText(&task, text); err == nil || task.Raw() != want {
			t.Errorf("%q: got %q, %v", text, task.Raw(), err)
		}
	}
}
