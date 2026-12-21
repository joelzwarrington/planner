package events

import (
	"fmt"
	"io"
	"os"
	"time"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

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
		Args: cobra.ExactArgs(1),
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
				return fmt.Errorf("%s: %w", name, err)
			}

			result := planner.ImportEvents(existing, imported, update)
			if !dryRun && result.Changed() {
				if err := planner.SaveEvents(result.Events); err != nil {
					return err
				}
			}

			logger := log.FromContext(cmd.Context())
			for _, w := range append(warnings, result.Warnings...) {
				logger.Warn(w.String())
			}
			message := "imported"
			if dryRun {
				message = "dry run, nothing was saved"
				for _, i := range result.Added {
					logEvent(cmd, "would add", result.Events, i)
				}
				for _, i := range result.Updated {
					logEvent(cmd, "would update", result.Events, i)
				}
			}
			for _, i := range result.Removed {
				if dryRun {
					logEvent(cmd, "would remove", existing, i)
				} else {
					logEvent(cmd, "removed", existing, i)
				}
			}
			logger.Info(message, "added", len(result.Added), "updated", len(result.Updated),
				"removed", len(result.Removed), "skipped", result.Skipped)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.BoolVar(&update, "update", false, "replace events that were already imported")
	flags.BoolVar(&dryRun, "dry-run", false, "log what would change without saving")
	return cmd
}
