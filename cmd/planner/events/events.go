// Package events implements the "planner events" command.
package events

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
)

// NewCommand returns the "events" command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "events",
		Aliases: []string{"event"},
		Short:   "Manage calendar events",
		Long:    "Manage calendar events.\n\nWithout a command, this lists upcoming events.",
		Args:    command.NoArgs,
	}
	list := newListCommand()
	cli.DefaultTo(cmd, list)
	cmd.AddCommand(
		newAddCommand(),
		list,
		newEditCommand(),
		newRemoveCommand(),
		newExportCommand(),
		newImportCommand(),
	)
	return cmd
}

func newAddCommand() *cobra.Command {
	var start, end, location, every, until, notes string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:     "add <text>...",
		Aliases: []string{"new"},
		Short:   "Add an event",
		Long: `Add an event.

The text can include +projects, @contexts and any other calendar.txt attributes,
such as remind:1d or tz:America/Toronto.`,
		Example: `  planner events add "Roadmap review +Launch" -s "tomorrow 09:00" -e 12:00 -l "Room 4"
  planner events add "Team sync" -s "2027-01-05 10:30" --every tue --until 2027-06-30`,
		Args: command.MinArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("start") { // before Cobra checks it
				return errors.New(`missing --start, such as --start "tomorrow 09:00"`)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			events, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			e, err := planner.NewEvent(strings.Join(args, " "), planner.EventFields{
				Start:    &start,
				End:      &end,
				Projects: projects,
				Contexts: contexts,
				Location: cli.NonEmpty(location),
				Notes:    cli.NonEmpty(notes),
				Every:    cli.NonEmpty(every),
				Until:    cli.NonEmpty(until),
			})
			if err != nil {
				return flagError(err)
			}
			events = append(events, e)
			if err := planner.SaveEvents(events); err != nil {
				return err
			}
			showEvents(cmd, "Added", events, []int{len(events) - 1})
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&start, "start", "s", "", "when it starts, as a date or \"date HH:MM\" (required)")
	flags.StringVarP(&end, "end", "e", "", "when it ends, as a date, \"date HH:MM\", or HH:MM on the start date")
	flags.StringVarP(&location, "location", "l", "", "where the event takes place, as text")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project name to add the event to (repeatable)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context name to add the event to (repeatable)")
	flags.StringVar(&every, "every", "", "rule for how often to repeat, such as day, 2weeks or mon,wed")
	flags.StringVar(&until, "until", "", "last date the event can repeat on")
	flags.StringVar(&notes, "notes", "", "notes about the event, as text")
	if err := cmd.MarkFlagRequired("start"); err != nil {
		panic(err)
	}
	return cmd
}

func newListCommand() *cobra.Command {
	var from, to string
	var projects, contexts []string
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List upcoming events, including repeats",
		Args:    command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			first, err := planner.ParseDate(from)
			if err != nil {
				return fmt.Errorf("--from: %w", err)
			}
			last := first.AddDate(0, 0, 6)
			if to != "" {
				if last, err = planner.ParseDate(to); err != nil {
					return fmt.Errorf("--to: %w", err)
				}
				if last.Before(first) {
					return errors.New("--to can't be before --from")
				}
			}
			wantProjects, wantContexts, err := parseFilter(projects, contexts)
			if err != nil {
				return err
			}

			events, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			found := planner.Occurrences(events, first, last)
			found = slices.DeleteFunc(found, func(o calendartxt.Occurrence) bool {
				return !planner.MatchesAny(o.Projects, wantProjects) || !planner.MatchesAny(o.Contexts, wantContexts)
			})

			if asJSON {
				items := []eventJSON{}
				for _, o := range found {
					items = append(items, newEventJSON(o, events[o.Index]))
				}
				return cli.WriteJSON(cmd.OutOrStdout(), items)
			}
			if len(found) == 0 {
				return nil
			}
			styles, format := cli.NewStyles(cmd.OutOrStdout()), planner.EventLine(calendartxt.Event{})
			var rows [][]string
			for _, o := range found {
				date, clock := planner.FormatWhen(o.Event)
				text := planner.EventSummary(o.Event)
				if o.Status == calendartxt.Cancelled {
					text = styles.Muted(text)
				} else {
					// The rest is the location and status, which aren't written like this.
					rest := strings.TrimPrefix(text, o.Summary())
					text = styles.Line(format, o.Summary())
					if rest != "" {
						text += " " + styles.Muted(rest)
					}
				}
				rows = append(rows, []string{styles.Number(o.Index), styles.Date(date), styles.Date(clock), text})
			}
			return cli.WriteRows(cmd.OutOrStdout(), rows)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&from, "from", "today", "first date to list")
	flags.StringVar(&to, "to", "", "last date to list (default 6 days after --from)")
	flags.StringArrayVarP(&projects, "project", "P", nil, "only list events in the project with this name (repeatable, matches any)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "only list events in the context with this name (repeatable, matches any)")
	flags.BoolVar(&asJSON, "json", false, "print events as JSON")
	return cmd
}

// parseFilter checks the values of the --project and --context flags.
func parseFilter(projects, contexts []string) (wantProjects, wantContexts []string, err error) {
	if wantProjects, err = planner.ParseNames("+", projects); err != nil {
		return nil, nil, fmt.Errorf("--project: %w", err)
	}
	if wantContexts, err = planner.ParseNames("@", contexts); err != nil {
		return nil, nil, fmt.Errorf("--context: %w", err)
	}
	return wantProjects, wantContexts, nil
}

func newEditCommand() *cobra.Command {
	var description, start, end, location, every, until, notes string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:   "edit <number>",
		Short: "Edit an event, including all of its repeats",
		Long: `Edit an event, including all of its repeats.

If only the start changes, the event keeps its duration.`,
		Example: `  planner events edit 3 --start "2027-01-05 11:00" --location ""`,
		Args:    command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cli.LocalFlagsChanged(cmd) {
				return errors.New("nothing to change, use flags to say what to edit, such as --start tomorrow")
			}
			events, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(events), "event")
			if err != nil {
				return err
			}
			var fields planner.EventFields
			for name, field := range map[string]struct {
				value *string
				dst   **string
			}{
				"description": {&description, &fields.Description},
				"start":       {&start, &fields.Start},
				"end":         {&end, &fields.End},
				"location":    {&location, &fields.Location},
				"notes":       {&notes, &fields.Notes},
				"every":       {&every, &fields.Every},
				"until":       {&until, &fields.Until},
			} {
				if cmd.Flags().Changed(name) {
					*field.dst = field.value
				}
			}
			if cmd.Flags().Changed("project") {
				fields.Projects = projects
			}
			if cmd.Flags().Changed("context") {
				fields.Contexts = contexts
			}
			if err := planner.EditEvent(&events[indexes[0]], fields); err != nil {
				return flagError(err)
			}
			if err := planner.SaveEvents(events); err != nil {
				return err
			}
			showEvents(cmd, "Edited", events, indexes)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&description, "description", "", "new description text")
	flags.StringVarP(&start, "start", "s", "", "when it starts, as a date or \"date HH:MM\"")
	flags.StringVarP(&end, "end", "e", "", "when it ends, as a date, \"date HH:MM\", or HH:MM on the start date, or \"\" to remove it")
	flags.StringVarP(&location, "location", "l", "", "new location text, or \"\" to remove it")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project name to replace the projects with (repeatable), or \"\" to remove them")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context name to replace the contexts with (repeatable), or \"\" to remove them")
	flags.StringVar(&every, "every", "", "new rule for how often to repeat, such as day, 2weeks or mon,wed, or \"\" to stop repeating")
	flags.StringVar(&until, "until", "", "last date the event can repeat on, or \"\" for no end")
	flags.StringVar(&notes, "notes", "", "new notes text, or \"\" to remove them")
	return cmd
}

func newRemoveCommand() *cobra.Command {
	var date string
	cmd := &cobra.Command{
		Use:     "remove <number>... | <text>...",
		Aliases: []string{"rm"},
		Short:   "Remove events, including all of their repeats",
		Long: `Remove events by their numbers, or the one that matches the text, including all
of their repeats.

The text can have any words of the event, which can be abbreviated. If multiple
events match, they're listed and none are removed.`,
		Example: `  planner events remove 5 --date 2027-02-02
  planner events remove roadmap review`,
		Args: command.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			skip := cmd.Flags().Changed("date")
			events, err := planner.LoadEvents()
			if err != nil {
				return err
			}
			indexes, err := cli.FindItems(args, events, "event", planner.SearchEvents, planner.EventText)
			if err != nil {
				return err
			}
			if skip && len(indexes) > 1 {
				return errors.New("--date can only be used with one event")
			}
			if skip {
				return skipOccurrence(cmd, events, indexes[0], date)
			}

			indexes = planner.WithReplacements(events, indexes)
			if err := planner.SaveEvents(planner.Remove(events, indexes)); err != nil {
				return err
			}
			showEvents(cmd, "Removed", events, indexes)
			return nil
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "only skip the occurrence on this date (takes one event)")
	return cmd
}

// skipOccurrence makes a repeating event skip its occurrence on a date.
func skipOccurrence(cmd *cobra.Command, events []calendartxt.Event, i int, date string) error {
	day, err := planner.ParseDate(date)
	if err != nil {
		return fmt.Errorf("--date: %w", err)
	}
	switch err := planner.SkipOccurrence(events, i, day); {
	case errors.Is(err, planner.ErrNotRepeating):
		return fmt.Errorf("event %d doesn't repeat, remove it without --date", i+1)
	case errors.Is(err, planner.ErrNoOccurrence):
		return fmt.Errorf("event %d has no occurrence on %s", i+1, planner.FormatDate(day))
	case err != nil:
		return err
	}
	if err := planner.SaveEvents(events); err != nil {
		return err
	}
	showEvents(cmd, "Skipped "+planner.FormatDate(day)+" of", events, []int{i})
	return nil
}

// showEvents tells what was done to the events at indexes.
func showEvents(cmd *cobra.Command, verb string, events []calendartxt.Event, indexes []int) {
	cli.SuccessItems(cmd, changedEvents(cmd, verb, events, indexes), "%s %s", verb, cli.Count(len(indexes), "event"))
}

// changedEvents returns the events at indexes to show. Unlike in the list, which has
// occurrences, they have everything that can be changed, such as how they repeat.
func changedEvents(cmd *cobra.Command, verb string, events []calendartxt.Event, indexes []int) []cli.Changed {
	styles := cli.NewStyles(cmd.ErrOrStderr())
	var items []cli.Changed
	for _, i := range indexes {
		text := planner.EventText(events[i])
		if events[i].Status == calendartxt.Cancelled {
			text = styles.Muted(text)
		} else {
			text = styles.Line(planner.EventLine(events[i]), text)
		}
		items = append(items, cli.Changed{Logged: planner.EventLog(verb, events[i]), Row: []string{styles.Number(i), text}})
	}
	return items
}

// flagError is [cli.FlagError] with advice on which flags to use.
func flagError(err error) error {
	switch {
	case errors.Is(err, planner.ErrStartsWithTime):
		return fmt.Errorf("%w, use --start and --end", err)
	case errors.Is(err, planner.ErrNotRepeating):
		return fmt.Errorf("%w, use --every as well", cli.FlagError(err))
	}
	return cli.FlagError(err)
}

type eventJSON struct {
	Number      int               `json:"number"`
	Start       string            `json:"start"`
	End         string            `json:"end,omitempty"`
	AllDay      bool              `json:"allDay"`
	Description string            `json:"description"`
	Projects    []string          `json:"projects,omitempty"`
	Contexts    []string          `json:"contexts,omitempty"`
	Location    string            `json:"location,omitempty"`
	URL         string            `json:"url,omitempty"`
	Notes       string            `json:"notes,omitempty"`
	Status      string            `json:"status,omitempty"`
	ID          string            `json:"id,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Raw         string            `json:"raw"`
}

// newEventJSON returns the JSON for an occurrence of e.
func newEventJSON(o calendartxt.Occurrence, e calendartxt.Event) eventJSON {
	layout := time.RFC3339
	if o.AllDay {
		layout = time.DateOnly
	}
	item := eventJSON{
		Number:      o.Index + 1,
		Start:       o.Start.Format(layout),
		AllDay:      o.AllDay,
		Description: o.Description,
		Projects:    o.Projects,
		Contexts:    o.Contexts,
		Location:    o.Location,
		URL:         o.URL,
		Notes:       o.Notes,
		Status:      string(o.Status),
		ID:          o.ID,
		Tags:        o.Tags,
		Raw:         e.Raw(),
	}
	if !o.End.IsZero() {
		item.End = o.End.Format(layout)
	}
	return item
}
