package events

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/ics"
	"joelw.dev/planner/internal/planner"
)

func newImportCommand() *cobra.Command {
	var update, dryRun bool
	cmd := &cobra.Command{
		Use:   "import <file>",
		Short: "Import events from an iCalendar (.ics) file",
		Long: `Import events from an iCalendar (.ics) file, or from stdin if the file is "-".

Events that were already imported are skipped. With --update they are replaced,
which overwrites your changes to them, except that projects, contexts and tags
are kept. Moved occurrences of an updated event are removed if they aren't in the
file.`,
		Example: `  planner events import --dry-run calendar.ics
  curl https://example.com/calendar.ics | planner events import --update -`,
		Args: command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			existing, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			var in io.Reader = cmd.InOrStdin()
			name := "stdin"
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				in, name = f, args[0]
			}
			imported, warnings, err := ics.Parse(in, time.Local)
			if err != nil {
				return fmt.Errorf("can't read %s as iCalendar: %w", name, planner.WithoutPackage(err))
			}

			result := planner.ImportEvents(existing, imported, update)
			if !dryRun && result.Changed() {
				if err := planner.SaveEvents(result.Events); err != nil {
					return err
				}
			}

			for _, w := range append(warnings, result.Warnings...) {
				cli.Warn(cmd, "%s", w)
			}
			if dryRun {
				would := func(verb string, events []calendartxt.Event, indexes []int) {
					for _, i := range indexes {
						cli.InfoAs(cmd, planner.EventLog("Would "+verb, events[i]), "Would %s event %d: %s", verb, i+1, planner.EventText(events[i]))
					}
				}
				would("add", result.Events, result.Added)
				would("update", result.Events, result.Updated)
				would("remove", existing, result.Removed)
			} else {
				for _, i := range result.Removed {
					showEvent(cmd, "Removed", existing, i)
				}
			}
			counts := fmt.Sprintf("%d added, %d updated, %d removed, %d skipped",
				len(result.Added), len(result.Updated), len(result.Removed), result.Skipped)
			switch {
			case dryRun:
				cli.Info(cmd, "Dry run, nothing was saved: %s", counts)
			case result.Changed():
				cli.Success(cmd, "Imported events: %s", counts)
			default:
				cli.Info(cmd, "Nothing to import: %s", counts)
			}
			return nil
		},
	}
	flags := cmd.Flags()
	flags.BoolVar(&update, "update", false, "replace events that were already imported")
	flags.BoolVar(&dryRun, "dry-run", false, "show what would change without saving")
	return cmd
}
