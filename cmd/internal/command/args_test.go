package command

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestArgs(t *testing.T) {
	root := &cobra.Command{Use: "app"}
	run := func(*cobra.Command, []string) {}
	remove := &cobra.Command{Use: "remove <number>... | <text>...", Run: run}
	login := &cobra.Command{Use: "login <server>", Run: run}
	root.AddCommand(remove, login)
	for _, tt := range []struct {
		name  string
		cmd   *cobra.Command
		check cobra.PositionalArgs
		args  []string
		want  string
	}{
		{"none", root, NoArgs, nil, ""},
		{"similar command", root, NoArgs, []string{"lgoin"}, `unknown command "lgoin" for "app", maybe you meant "login"`},
		{"unknown command", root, NoArgs, []string{"something"}, `unknown command "something" for "app"`},
		{"exact", login, ExactArgs(1), []string{"a"}, ""},
		{"missing", login, ExactArgs(1), nil, `missing <server>, use "app login <server>"`},
		{"unexpected", login, ExactArgs(1), []string{"a", "b"}, `unexpected argument "b" for "app login"`},
		{"missing either", remove, MinArgs(1), nil, `missing <number> or <text>, use "app remove <number>... | <text>..."`},
		{"several", remove, MinArgs(1), []string{"1", "2"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			if err := tt.check(tt.cmd, tt.args); err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
