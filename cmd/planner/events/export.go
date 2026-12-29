package events

import (
	"io"

	"github.com/spf13/cobra"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
)

func newExportCommand() *cobra.Command {
	var output string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export events as an iCalendar (.ics) file",
		Long: `Export events as an iCalendar (.ics) file.

If only part of a repeating event matches --project and --context, such as an
occurrence that was moved, all of it is exported.`,
		Example: `  planner events export -o calendar.ics
  planner events export -P Launch > launch.ics`,
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			wantProjects, wantContexts, err := parseFilter(projects, contexts)
			if err != nil {
				return err
			}
			events, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			events = planner.FilterEvents(events, wantProjects, wantContexts)
			if output == "" || output == "-" {
				return calendartxt.WriteICS(cmd.OutOrStdout(), events)
			}
			if err := planner.WriteFile(output, func(w io.Writer) error { return calendartxt.WriteICS(w, events) }); err != nil {
				return err
			}
			cli.Success(cmd, "Exported %s to %s", cli.Count(len(events), "event"), output)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&output, "output", "o", "", "file to write to instead of stdout, replacing it if it exists")
	flags.StringArrayVarP(&projects, "project", "P", nil, "only export events in the project with this name (repeatable, matches any)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "only export events in the context with this name (repeatable, matches any)")
	return cmd
}
