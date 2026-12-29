package command

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// NoArgs is like [cobra.NoArgs], but its error suggests a command that's similar.
func NoArgs(cmd *cobra.Command, args []string) error { return MaxArgs(0)(cmd, args) }

// ExactArgs is like [cobra.ExactArgs], but its error names what's missing.
func ExactArgs(n int) cobra.PositionalArgs { return cobra.MatchAll(MinArgs(n), MaxArgs(n)) }

// MinArgs is like [cobra.MinimumNArgs], but its error names what's missing, which
// it gets from the command's usage.
func MinArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) >= n {
			return nil
		}
		_, usage, _ := strings.Cut(cmd.Use, " ")
		missing := strings.NewReplacer("...", "", " | ", " or ").Replace(usage)
		return fmt.Errorf("missing %s, use \"%s %s\"", missing, cmd.CommandPath(), usage)
	}
}

// MaxArgs is like [cobra.MaximumNArgs], but its error names what's unexpected.
func MaxArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) <= n {
			return nil
		}
		if !cmd.HasAvailableSubCommands() {
			return fmt.Errorf("unexpected argument %q for %q", args[n], cmd.CommandPath())
		}
		message := fmt.Sprintf("unknown command %q for %q", args[n], cmd.CommandPath())
		cmd.SuggestionsMinimumDistance = 2 // Cobra's default, which it only sets itself
		if similar := cmd.SuggestionsFor(args[n]); len(similar) > 0 {
			message += fmt.Sprintf(", maybe you meant %q", similar[0])
		}
		return errors.New(message)
	}
}
