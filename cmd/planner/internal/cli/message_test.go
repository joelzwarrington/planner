package cli

import (
	"bytes"
	"errors"
	"testing"

	"github.com/spf13/cobra"
)

func TestMessages(t *testing.T) {
	var got bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetErr(&got)
	Success(cmd, "Added task %d: %s", 1, "Call\x1b[2J Mom 100%")
	Info(cmd, "Nothing to do")
	Warn(cmd, "Careful")
	Error(&got, errors.New("line 1\nline 2\n"))
	want := "✓ Added task 1: Call [2J Mom 100%\n𝑖 Nothing to do\n! Careful\n✗ line 1\n  line 2\n"
	if got.String() != want {
		t.Errorf("got\n%q\nwant\n%q", got.String(), want)
	}
}

func TestCount(t *testing.T) {
	for n, want := range map[int]string{0: "0 events", 1: "1 event", 2: "2 events"} {
		if got := Count(n, "event"); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
