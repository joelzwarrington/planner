package command

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/theme"
)

func TestExecuteShowsHelp(t *testing.T) {
	var out bytes.Buffer
	cmd := &cobra.Command{Use: "app", Short: "Do things", Example: "  app --fast", Run: func(*cobra.Command, []string) {}}
	cmd.AddCommand(&cobra.Command{Use: "sub", Short: "Do less", Run: func(*cobra.Command, []string) {}})
	cmd.SetArgs([]string{"--help"})
	cmd.SetOut(&out)
	if err := Execute(t.Context(), cmd, theme.Default()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Do things", "USAGE", "EXAMPLES", "app --fast", "COMMANDS", "Do less", "FLAGS"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help doesn't have %q:\n%s", want, &out)
		}
	}
	if strings.Contains(out.String(), "completion") {
		t.Errorf("help has the completion command:\n%s", &out)
	}
}

func TestExecuteShowsError(t *testing.T) {
	var out bytes.Buffer
	failed := errors.New("--file: can't read \x1b[2Jtodo.txt")
	cmd := &cobra.Command{Use: "app", RunE: func(*cobra.Command, []string) error { return failed }}
	cmd.SetArgs([]string{})
	cmd.SetErr(&out)
	if err := Execute(t.Context(), cmd, theme.Default()); !errors.Is(err, failed) {
		t.Errorf("got error %v, want %v", err, failed)
	}
	if want := "app: --file: can't read  [2Jtodo.txt\n"; out.String() != want {
		t.Errorf("got %q, want %q", &out, want)
	}
}

func TestSentence(t *testing.T) {
	for s, want := range map[string]string{
		"":                      "",
		"can't connect":         "Can't connect",
		"there is no task 9":    "There is no task 9",
		"--due: invalid date":   "--due: invalid date",
		"todo.txt not found":    "todo.txt not found",
		"https://a.b took long": "https://a.b took long",
		`"zzz" isn't a number`:  `"zzz" isn't a number`,
	} {
		if got := sentence(s); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestMessageOfFileError(t *testing.T) {
	_, err := os.Open("missing.ics")
	if got := message(err); !strings.HasPrefix(got, "can't open missing.ics: ") {
		t.Errorf("got %q", got)
	}
}
