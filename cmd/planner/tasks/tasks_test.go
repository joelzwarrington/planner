package tasks

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runWithInput(t, "", args...)
}

func runWithInput(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewCommand()
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(in))
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

const sample = `(A) 2026-12-01 Email @bob about +Launch plans due:2026-12-24
Call Mom +Family @phone

x 2026-12-19 2026-12-01 Water the plants @home
`

func setup(t *testing.T, content string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.WriteFile(planner.TasksFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestChanges(t *testing.T) {
	today := planner.FormatDate(planner.Today())
	const (
		email = "(A) 2026-12-01 Email @bob about +Launch plans due:2026-12-24\n"
		call  = "Call Mom +Family @phone\n"
		water = "x 2026-12-19 2026-12-01 Water the plants @home\n"
	)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"add", []string{"add", "Buy", "milk"}, email + call + water + today + " Buy milk\n"},
		{"new", []string{"new", "Buy", "milk"}, email + call + water + today + " Buy milk\n"},
		{
			"add with flags",
			[]string{"add", "Ask @bob for +Launch notes", "-p", "b", "-P", "Launch", "-P", "+Work", "-c", "desk", "-d", "2026-12-30"},
			email + call + water + "(B) " + today + " Ask @bob for +Launch notes +Work @desk due:2026-12-30\n",
		},
		{
			"edit in place",
			[]string{"edit", "1", "-p", "", "-P", "Work", "-P", "Launch", "--due", "2026-12-25"},
			"2026-12-01 Email @bob about +Launch plans due:2026-12-25 +Work\n" + call + water,
		},
		{
			"edit to remove",
			[]string{"edit", "1", "-P", "", "-c", "", "--due", ""},
			"(A) 2026-12-01 Email about plans\n" + call + water,
		},
		{"done", []string{"done", "2", "3", "2"}, email + "x " + today + " Call Mom +Family @phone\n" + water},
		{"undo", []string{"undo", "3"}, email + call + "2026-12-01 Water the plants @home\n"},
		{"remove", []string{"rm", "3", "1"}, call},
		{"remove by text", []string{"rm", "call", "mom"}, email + water},
		{"remove by abbreviated text", []string{"rm", "plnts"}, email + call},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, sample)
			if _, err := run(t, tt.args...); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(planner.TasksFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestAddFromStdin(t *testing.T) {
	today := planner.FormatDate(planner.Today())
	const existing = "Call Mom +Family @phone\n"
	const lines = "Buy milk\r\n\n  \n  (C) 2026-12-02 Ask @bob +Work\nCall Dad"
	tests := []struct {
		name    string
		in      string
		args    []string
		want    string // what's added to the file
		wantErr bool
	}{
		{"lines", lines, nil, today + " Buy milk\n(C) 2026-12-02 Ask @bob +Work\n" + today + " Call Dad\n", false},
		{
			"flags apply to all", "Buy milk\n(C) 2026-12-02 Ask @bob +Work\n",
			[]string{"-p", "b", "-P", "Work", "-d", "2026-12-30"},
			"(B) " + today + " Buy milk +Work due:2026-12-30\n(B) 2026-12-02 Ask @bob +Work due:2026-12-30\n", false,
		},
		{"empty", "", nil, "", false},
		{"blank lines", "\n \n", nil, "", false},
		{"invalid flag", lines, []string{"--due", "soon"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, existing)
			_, err := runWithInput(t, tt.in, append([]string{"add", "-"}, tt.args...)...)
			if (err != nil) != tt.wantErr {
				t.Errorf("got error %v, want one: %t", err, tt.wantErr)
			}
			got, err := os.ReadFile(planner.TasksFile)
			if err != nil {
				t.Fatal(err)
			}
			if want := existing + tt.want; string(got) != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestErrorsLeaveFileUnchanged(t *testing.T) {
	for _, args := range [][]string{
		{"add", " "},
		{"add", "a", "-p", "AB"},
		{"add", "a", "-P", "two words"},
		{"add", "a", "--due", "soon"},
		{"edit", "1"},
		{"edit", "1", "--description", ""},
		{"done", "1", "4"},
		{"remove", "0"},
		{"remove", ""},
		{"remove", "dentist"},
		{"remove", "a"},
		{"undo", "one"},
		{"list", "--all", "--done"},
		{"--all", "--done"},
		{"unknown"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			setup(t, sample)
			if _, err := run(t, args...); err == nil {
				t.Error("got no error")
			}
			if got, _ := os.ReadFile(planner.TasksFile); string(got) != sample {
				t.Errorf("file changed to\n%s", got)
			}
		})
	}
}

func TestRemoveMultipleMatches(t *testing.T) {
	setup(t, "Call Mom id:a\nBuy milk\nx Call Dad\n")
	_, err := run(t, "rm", "call")
	const want = `multiple tasks match "call":
1  Call Mom
3  x Call Dad
use the number of one, such as 1`
	if err == nil || err.Error() != want {
		t.Errorf("got error %v, want %s", err, want)
	}
}

func TestList(t *testing.T) {
	tests := []struct {
		args string
		want string // numbers of the listed tasks
	}{
		{"", "1 2"},
		{"--done", "3"},
		{"-P Family", "2"},
		{"list", "1 2"},
		{"list --all", "1 2 3"},
		{"list --done", "3"},
		{"list -p a", "1"},
		{"list -P Launch -P Family", "1 2"},
		{"list -c @phone", "2"},
		{"list --due 2026-12-24", "1"},
		{"list --due 2026-12-23", ""},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			setup(t, sample)
			out, err := run(t, strings.Fields(tt.args)...)
			if err != nil {
				t.Fatal(err)
			}
			var numbers []string
			for line := range strings.Lines(out) {
				numbers = append(numbers, strings.Fields(line)[0])
			}
			if got := strings.Join(numbers, " "); got != tt.want {
				t.Errorf("listed %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMessages(t *testing.T) {
	today := planner.FormatDate(planner.Today())
	const (
		water = "3  x 2026-12-19 2026-12-01 Water the plants @home\n"
		call  = "2  Call Mom +Family @phone\n"
	)
	tests := []struct {
		name, in, args, want string
	}{
		{"add", "", "add Buy milk", "✓ Added 1 task\n4  " + today + " Buy milk\n"},
		{"add several", strings.Repeat("a\n", 7), "add -", "✓ Added 7 tasks\n" +
			"4   " + today + " a\n5   " + today + " a\n6   " + today + " a\n7   " + today + " a\n" +
			"8   " + today + " a\n9   " + today + " a\n10  " + today + " a\n"},
		{"edit", "", "edit 2 -p b", "✓ Edited 1 task\n2  (B) Call Mom +Family @phone\n"},
		{"done", "", "done 2 3", "𝑖 1 task is already done\n" + water + "✓ Completed 1 task\n2  x " + today + " Call Mom +Family @phone\n"},
		{"undo", "", "undo 1 2", "𝑖 2 tasks are not done\n1  (A) 2026-12-01 Email @bob about +Launch plans due:2026-12-24\n" + call},
		{"remove", "", "rm 3 2", "✓ Removed 2 tasks\n" + call + water},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, sample)
			var got bytes.Buffer
			cmd := NewCommand()
			cmd.SetArgs(strings.Fields(tt.args))
			cmd.SetIn(strings.NewReader(tt.in))
			cmd.SetOut(io.Discard)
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

// Completed tasks have the same styles as others, after their x.
func TestTaskRowDone(t *testing.T) {
	styles := cli.NewStyles(io.Discard)
	open := todotxt.ParseTask("(A) Call Mom +Family @phone due:2026-12-24")
	done := open
	done.Done = true
	rest := taskRow(styles, []todotxt.Task{open}, 0)[1]
	if got := taskRow(styles, []todotxt.Task{done}, 0)[1]; !strings.HasSuffix(got, rest) || !strings.Contains(rest, "\x1b[") {
		t.Errorf("got %q, want it to end with %q", got, rest)
	}
}

func TestListCompletedCount(t *testing.T) {
	const more = sample + "x 2026-12-20 Sweep @home\n"
	tests := []struct {
		name, content, args, want string
	}{
		{"one", sample, "list", "\n✓ 1 completed task\n"},
		{"multiple", more, "list", "\n✓ 2 completed tasks\n"},
		{"without subcommand", more, "", "\n✓ 2 completed tasks\n"},
		{"only completed match", more, "list -c home", "✓ 2 completed tasks\n"},
		{"none match", more, "list -c phone", ""},
		{"none completed", "Call Mom\n", "list", ""},
		{"all", more, "list --all", ""},
		{"done", more, "list --done", ""},
		{"json", more, "list --json", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, tt.content)
			var got bytes.Buffer
			cmd := NewCommand()
			cmd.SetArgs(strings.Fields(tt.args))
			cmd.SetOut(io.Discard)
			cmd.SetErr(&got)
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestListJSONEmpty(t *testing.T) {
	setup(t, "")
	out, err := run(t, "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if out != "[]\n" {
		t.Errorf("got %q, want an empty array", out)
	}
}

func TestMissingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := run(t, "add", "a"); err == nil || !strings.Contains(err.Error(), "planner init") {
		t.Errorf("got error %v, want one suggesting planner init", err)
	}
	if _, err := os.Stat(planner.TasksFile); err == nil {
		t.Error("add created the file")
	}
}

func TestSaveKeepsLinkAndMode(t *testing.T) {
	setup(t, sample)
	if err := os.Rename(planner.TasksFile, "real.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", planner.TasksFile); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "rm", "1"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(planner.TasksFile); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link was replaced: %v, %v", info, err)
	}
	if info, err := os.Stat("real.txt"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode changed: %v, %v", info, err)
	}
}
