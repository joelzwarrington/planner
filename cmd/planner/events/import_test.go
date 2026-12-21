package events

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"charm.land/log/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/ics"
	"joelw.dev/planner/internal/planner"
)

// writeICS writes lines of a calendar.txt file to in.ics. Each is written on its
// own, so that they can have the same ID.
func writeICS(t *testing.T, text string) {
	t.Helper()
	var b bytes.Buffer
	for line := range strings.Lines(text) {
		events, err := calendartxt.Parse(strings.NewReader(line), time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if err := ics.Write(&b, events); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("in.ics", b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readCalendar(t *testing.T) string {
	t.Helper()
	got, err := os.ReadFile(planner.EventsFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestImport(t *testing.T) {
	const (
		sync  = "2027-01-05 10:30 Sync every:tue id:sync\n"
		moved = "2027-01-13 10:30 Sync, moved id:sync replaces:2027-01-12\n"
		other = "2027-01-20 10:30 Sync, moved id:sync replaces:2027-01-19\n"
		rent  = "2027-01-01 Rent\n"
	)
	tests := []struct {
		name   string
		file   string
		ics    string
		want   string
		update string // the result with --update, if it's different
	}{
		{"new", rent, sync + moved, rent + sync + moved, ""},
		{"existing", sync + moved, sync + moved, sync + moved, ""},
		{"new replacement", sync, sync + moved, sync + moved, ""},
		{"same ID twice", "", sync + "2027-02-02 Other id:sync\n" + moved + moved, sync + moved, ""},
		{
			"changed", sync + rent, "2027-01-05 11:00 Sync every:tue id:sync loc:Cafe\n", sync + rent,
			"2027-01-05 11:00 Sync every:tue id:sync loc:Cafe\n" + rent,
		},
		{"replacement gone from the file", sync + moved + other + rent, sync + other, sync + moved + other + rent, sync + other + rent},
		{"only a replacement", sync + moved + other, moved, sync + moved + other, ""},
		{
			"keeps projects, contexts and tags",
			"2027-01-05 10:30 Sync with @bob about +Launch id:sync foo:bar a:b\n",
			"2027-01-05 11:00 Sync with about +Work id:sync a:c\n",
			"2027-01-05 10:30 Sync with @bob about +Launch id:sync foo:bar a:b\n",
			"2027-01-05 11:00 Sync with @bob about +Launch id:sync foo:bar a:c +Work\n",
		},
		{
			"changed description",
			"2027-01-05 10:30 Sync +Launch id:sync foo:bar\n",
			"2027-01-05 10:30 Call with @ann today id:sync\n",
			"2027-01-05 10:30 Sync +Launch id:sync foo:bar\n",
			"2027-01-05 10:30 Call with @ann today id:sync +Launch foo:bar\n",
		},
		{
			"keeps the wording if nothing changed",
			"2027-01-05 10:30 id:sync +Launch Sync  loc:Cafe\n",
			"2027-01-05 10:30 Sync loc:Cafe id:sync\n",
			"2027-01-05 10:30 id:sync +Launch Sync  loc:Cafe\n", "",
		},
	}
	for _, tt := range tests {
		for _, update := range []bool{false, true} {
			name, args, want := tt.name, []string{"import", "in.ics"}, tt.want
			if update {
				name += " --update"
				args = append(args, "--update")
				if tt.update != "" {
					want = tt.update
				}
			}
			t.Run(name, func(t *testing.T) {
				setup(t, tt.file)
				writeICS(t, tt.ics)
				if _, err := run(t, append(args, "--dry-run")...); err != nil {
					t.Fatal(err)
				}
				if got := readCalendar(t); got != tt.file {
					t.Errorf("--dry-run changed the file to\n%s", got)
				}
				for range 2 { // the second time changes nothing
					if _, err := run(t, args...); err != nil {
						t.Fatal(err)
					}
					if got := readCalendar(t); got != want {
						t.Errorf("got\n%s\nwant\n%s", got, want)
					}
				}
			})
		}
	}
}

func TestImportOwnExport(t *testing.T) {
	// Two of them are the same.
	const content = "2027-01-01 Rent +Home\n2027-01-01 Rent +Home\n2027-01-05 10:30 Sync with @bob about +Launch every:tue foo:bar\n"
	setup(t, content)
	if _, err := run(t, "export", "-o", "out.ics"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "import", "out.ics"); err != nil {
		t.Fatal(err)
	}
	if got := readCalendar(t); got != content {
		t.Errorf("got\n%s\nwant no changes", got)
	}

	// Into an empty calendar, and as an update, they get IDs.
	exported, err := os.ReadFile("out.ics")
	if err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, file := range []string{"", content} {
		setup(t, file)
		if err := os.WriteFile("out.ics", exported, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, "import", "--update", "out.ics"); err != nil {
			t.Fatal(err)
		}
		events, err := planner.LoadEvents()
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 3 {
			t.Fatalf("got %d events", len(events))
		}
		var without strings.Builder
		for _, e := range events {
			if e.ID == "" {
				t.Errorf("no ID: %s", e.Raw())
			}
			e.ID = ""
			without.WriteString(e.Raw() + "\n")
		}
		results = append(results, without.String())
	}
	for _, got := range results {
		if got != content {
			t.Errorf("got\n%s\nwant\n%s", got, content)
		}
	}
}

func TestImportReplacementOfEventWithoutID(t *testing.T) {
	setup(t, "2027-01-05 10:30 Sync every:tue\n")
	events, err := planner.LoadEvents()
	if err != nil {
		t.Fatal(err)
	}
	id := ics.UIDs(events)[0]
	writeICS(t, "2027-01-05 10:30 Sync every:tue id:"+id+"\n2027-01-13 10:30 Sync id:"+id+" replaces:2027-01-12\n")
	if _, err := run(t, "import", "in.ics"); err != nil {
		t.Fatal(err)
	}
	want := "2027-01-05 10:30 Sync every:tue id:" + id + "\n2027-01-13 10:30 Sync id:" + id + " replaces:2027-01-12\n"
	if got := readCalendar(t); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestImportWithoutUID(t *testing.T) {
	setup(t, "")
	const in = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20270101\r\nSUMMARY:Rent\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	var logs bytes.Buffer
	for range 2 {
		cmd := NewCommand()
		cmd.SetArgs([]string{"import", "-"})
		cmd.SetIn(strings.NewReader(in))
		if err := cmd.ExecuteContext(log.WithContext(t.Context(), log.New(&logs))); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := readCalendar(t), "2027-01-01 Rent\n2027-01-01 Rent\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(logs.String(), "Rent: it has no ID") {
		t.Errorf("no warning in\n%s", &logs)
	}
}

func TestImportInvalid(t *testing.T) {
	const content = "2027-01-01 Rent\n"
	setup(t, content)
	if err := os.WriteFile("in.ics", []byte("not a calendar"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"in.ics", "missing.ics"} {
		if _, err := run(t, "import", name); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
	if got := readCalendar(t); got != content {
		t.Errorf("file changed to\n%s", got)
	}
}
