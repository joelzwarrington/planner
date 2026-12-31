package events

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/planner"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewCommand()
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func setup(t *testing.T, content string) {
	t.Helper()
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	t.Chdir(t.TempDir())
	if err := os.WriteFile(planner.EventsFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChanges(t *testing.T) {
	const sync = "2027-01-05 10:30-11:00 Sync with @bob about +Launch every:tue id:sync\n"
	const moved = "2027-01-13 14:00 Sync id:sync replaces:2027-01-12\n"
	tests := []struct {
		name string
		file string
		args []string
		want string
	}{
		{"add all day", sync, []string{"add", "Trip", "-s", "2027-02-01", "-e", "2027-02-03"}, sync + "2027-02-01..2027-02-03 Trip\n"},
		{"new", sync, []string{"new", "Trip", "-s", "2027-02-01"}, sync + "2027-02-01 Trip\n"},
		{
			"add with flags", "",
			[]string{"add", "Review +Launch remind:1d", "-s", "2027-02-01 09:00", "-e", "12:00", "-l", "Room 4", "-c", "office", "--every", "2weeks", "--until", "2027-06-30", "--notes", "a\nb"},
			`2027-02-01 09:00-12:00 Review +Launch remind:1d @office loc:"Room 4" every:2weeks until:2027-06-30 notes:"a\nb"` + "\n",
		},
		{"add ending another day", "", []string{"add", "Fly", "-s", "2027-02-01 09:00", "-e", "2027-02-03 10:00"}, "2027-02-01 09:00..2027-02-03 10:00 Fly\n"},
		{"moving keeps the duration", sync, []string{"edit", "1", "-s", "2027-01-06 23:45"}, "2027-01-06 23:45-00:15 Sync with @bob about +Launch every:tue id:sync\n"},
		{"moving keeps several days", "2027-02-01 09:00..2027-02-03 10:00 Fly\n", []string{"edit", "1", "-s", "2027-02-02 09:30"}, "2027-02-02 09:30..2027-02-04 10:30 Fly\n"},
		{"moving an all-day event", "2027-02-01..2027-02-03 Trip\n", []string{"edit", "1", "-s", "2027-02-27"}, "2027-02-27..2027-03-01 Trip\n"},
		{"giving an all-day event a time", "2027-02-01..2027-02-03 Trip\n", []string{"edit", "1", "-s", "2027-02-01 10:00"}, "2027-02-01 10:00 Trip\n"},
		{"changing the end", sync, []string{"edit", "1", "-e", "12:00"}, "2027-01-05 10:30-12:00 Sync with @bob about +Launch every:tue id:sync\n"},
		{"removing the end", sync, []string{"edit", "1", "-e", ""}, "2027-01-05 10:30 Sync with @bob about +Launch every:tue id:sync\n"},
		{"changing details", sync, []string{"edit", "1", "-l", "Cafe", "--every", "", "-P", ""}, "2027-01-05 10:30-11:00 Sync with @bob about id:sync loc:Cafe\n"},
		{"changing the rule keeps its end", "2027-01-05 Gym every:day until:2027-02-01\n", []string{"edit", "1", "--every", "mon,wed"}, "2027-01-05 Gym every:mon,wed until:2027-02-01\n"},
		{"until replaces count", "2027-01-05 Gym every:day count:3\n", []string{"edit", "1", "--until", "2027-02-01"}, "2027-01-05 Gym every:day until:2027-02-01\n"},
		{"remove", sync + "2027-01-01 Rent\n", []string{"rm", "2"}, sync},
		{"remove with replaced occurrences", sync + moved + "2027-01-01 Rent\n", []string{"rm", "1"}, "2027-01-01 Rent\n"},
		{"remove by text", sync + moved + "2027-01-01 Rent\n", []string{"rm", "sync"}, "2027-01-01 Rent\n"},
		{"skip by text", sync + "2027-01-01 Rent\n", []string{"rm", "sync", "bob", "--date", "2027-01-12"}, "2027-01-05 10:30-11:00 Sync with @bob about +Launch every:tue id:sync except:2027-01-12\n2027-01-01 Rent\n"},
		{"skip an occurrence", sync, []string{"rm", "1", "--date", "2027-01-12"}, "2027-01-05 10:30-11:00 Sync with @bob about +Launch every:tue id:sync except:2027-01-12\n"},
		{
			// Listed on the 13th in UTC.
			"skip by local date", "2027-01-05 20:00 Call every:tue tz:America/Toronto\n",
			[]string{"rm", "1", "--date", "2027-01-13"},
			"2027-01-05 20:00 Call every:tue tz:America/Toronto except:2027-01-12\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, tt.file)
			if _, err := run(t, tt.args...); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(planner.EventsFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestMessages(t *testing.T) {
	const content = "2027-01-05 10:30 Sync every:tue\n2027-01-01 Rent\n"
	for _, tt := range []struct{ args, want string }{
		{"add Trip -s 2027-02-01", "✓ Added 1 event\n3  2027-02-01 Trip\n"},
		{"edit 1 --every wed", "✓ Edited 1 event\n1  2027-01-05 10:30 Sync every:wed\n"},
		{"rm 1 2", "✓ Removed 2 events\n1  2027-01-05 10:30 Sync every:tue\n2  2027-01-01 Rent\n"},
		{"rm 1 --date 2027-01-12", "✓ Skipped 2027-01-12 of 1 event\n1  2027-01-05 10:30 Sync every:tue except:2027-01-12\n"},
	} {
		t.Run(tt.args, func(t *testing.T) {
			setup(t, content)
			var got bytes.Buffer
			cmd := NewCommand()
			cmd.SetArgs(strings.Fields(tt.args))
			cmd.SetErr(&got)
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got.String(), tt.want)
			}
		})
	}
}

func TestErrorsLeaveFileUnchanged(t *testing.T) {
	const content = "2027-01-05 10:30 Sync every:tue\n\n2027-01-01 Rent\n"
	for _, args := range [][]string{
		{"add", "a"},
		{"add", "a", "-s", "soon"},
		{"add", "a", "-s", "2027-01-01 9:00"},
		{"add", "a", "-s", "2027-01-01", "-e", "10:00"},
		{"add", "a", "-s", "2027-01-02", "-e", "2027-01-01"},
		{"add", "10:30 a", "-s", "2027-01-01"},
		{"add", "a", "-s", "2027-01-01", "--until", "2027-02-01"},
		{"add", "a", "-s", "2027-01-01", "--every", "sometimes"},
		{"add", "a", "-s", "2027-01-01", "--every", "day", "--until", "2026-01-01"},
		{"edit", "1"},
		{"edit", "3", "-l", "a"},
		{"edit", "1", "-s", ""},
		{"rm", "2", "--date", "2027-01-01"},
		{"rm", "1", "--date", "2027-01-06"},
		{"rm", "1", "2", "--date", "2027-01-05"},
		{"rm", "n"},
		{"rm", "dentist"},
		{"list", "--from", "2027-01-02", "--to", "2027-01-01"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			setup(t, content)
			if _, err := run(t, args...); err == nil {
				t.Error("got no error")
			}
			if got, _ := os.ReadFile(planner.EventsFile); string(got) != content {
				t.Errorf("file changed to\n%s", got)
			}
		})
	}
}

func TestList(t *testing.T) {
	setup(t, `2027-01-05 10:30-11:00 Sync with @bob about +Launch every:tue id:sync loc:"Room 4"
2027-01-13 22:00-02:00 Sync, moved id:sync replaces:2027-01-12
2027-01-11..2027-01-12 Trip +Family
2027-01-18 Too late
`)
	tests := []struct {
		args string
		want string
	}{
		{"list --from 2027-01-05 --to 2027-01-17", `1  Tue 2027-01-05                    10:30-11:00        Sync with @bob about +Launch (Room 4)
3  Mon 2027-01-11 to Tue 2027-01-12  all day            Trip +Family
2  Wed 2027-01-13                    22:00-02:00 (+1d)  Sync, moved
`},
		{"--from 2027-01-12 -P Family", "3  Mon 2027-01-11 to Tue 2027-01-12  all day  Trip +Family\n"},
		{"list --from 2027-01-12 -P Family", "3  Mon 2027-01-11 to Tue 2027-01-12  all day  Trip +Family\n"},
		{"list --from 2027-01-14 --to 2027-01-17 -c bob --json", "[]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			got, err := run(t, strings.Fields(tt.args)...)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
