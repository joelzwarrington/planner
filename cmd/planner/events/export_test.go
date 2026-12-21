package events

import (
	"os"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/ics"
)

func TestExport(t *testing.T) {
	const (
		sync  = "2027-01-05 10:30 Sync +Work every:tue id:sync\n"
		moved = "2027-01-13 14:00 Sync +Launch @office id:sync replaces:2027-01-12\n"
		rent  = "2027-01-01 Rent @home id:rent\n"
	)
	tests := []struct {
		args string
		want string
	}{
		{"export", sync + moved + rent},
		{"export -o -", sync + moved + rent},
		{"export -P Work", sync + moved},
		{"export -P Launch", sync + moved}, // only the moved occurrence matches
		{"export -P Work -c office", ""},
		{"export -c home -c office", sync + moved + rent},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			setup(t, sync+moved+rent)
			out, err := run(t, strings.Fields(tt.args)...)
			if err != nil {
				t.Fatal(err)
			}
			events, warnings, err := ics.Parse(strings.NewReader(out), time.Local)
			if err != nil || len(warnings) > 0 {
				t.Fatal(err, warnings)
			}
			var got strings.Builder
			if err := calendartxt.Write(&got, events); err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got.String(), tt.want)
			}
		})
	}
}

func TestExportToFile(t *testing.T) {
	setup(t, "2027-01-01 Rent\n")
	for range 2 { // creates it, then replaces it
		if out, err := run(t, "export", "-o", "out.ics"); err != nil || out != "" {
			t.Fatal(out, err)
		}
		if got, _ := os.ReadFile("out.ics"); strings.Count(string(got), "BEGIN:VEVENT") != 1 {
			t.Errorf("got\n%s", got)
		}
	}

	// Events can't share an ID.
	setup(t, "2027-01-01 A id:x\n2027-01-02 B id:x\n")
	if err := os.WriteFile("old.ics", []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old.ics", "new.ics"} {
		if _, err := run(t, "export", "-o", name); err == nil {
			t.Error("got no error")
		}
	}
	if got, _ := os.ReadFile("old.ics"); string(got) != "old" {
		t.Errorf("file changed to\n%s", got)
	}
	if entries, _ := os.ReadDir("."); len(entries) != 2 {
		t.Errorf("left files behind: %v", entries)
	}
}
