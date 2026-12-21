// Package events implements the "planner events" command.
package events

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/cmd/planner/internal/cli"
)

const file = "calendar.txt"

// NewCommand returns the "events" command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "events",
		Aliases: []string{"event"},
		Short:   "Manage calendar events",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newAddCommand(),
		newListCommand(),
		newEditCommand(),
		newRemoveCommand(),
	)
	return cmd
}

func load() ([]calendartxt.Event, error) {
	return cli.Load(file, func(r io.Reader) ([]calendartxt.Event, error) {
		return calendartxt.Parse(r, time.Local)
	})
}

func save(events []calendartxt.Event) error {
	return cli.Save(file, events, calendartxt.Write)
}

func newAddCommand() *cobra.Command {
	var start, end, location, every, until, notes string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:   "add <text>...",
		Short: "Add an event",
		Long: `Add an event.

The text can include +projects, @contexts and any other calendar.txt attributes,
such as remind:1d or tz:America/Toronto.`,
		Example: `  planner events add "Roadmap review +Launch" -s "tomorrow 09:00" -e 12:00 -l "Room 4"
  planner events add "Team sync" -s "2027-01-05 10:30" --every tue --until 2027-06-30`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			events, err := load()
			if err != nil {
				return err
			}
			startAt, err := parseWhen(start)
			if err != nil {
				return fmt.Errorf("--start: %w", err)
			}
			endAt, err := parseEnd(end)
			if err != nil {
				return fmt.Errorf("--end: %w", err)
			}
			e, err := parseEvent(startAt, endAt, strings.Join(args, " "))
			if err != nil {
				return err
			}

			names, err := cli.ParseNames("+", projects)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			e.Projects = cli.AddNames(e.Projects, names)
			if names, err = cli.ParseNames("@", contexts); err != nil {
				return fmt.Errorf("--context: %w", err)
			}
			e.Contexts = cli.AddNames(e.Contexts, names)
			if location != "" {
				e.Location = location
			}
			if notes != "" {
				e.Notes = notes
			}
			if every != "" {
				if err := setEvery(&e, every); err != nil {
					return err
				}
			}
			if until != "" {
				if err := setUntil(&e, until); err != nil {
					return err
				}
			}
			events = append(events, e)
			if err := save(events); err != nil {
				return err
			}
			logEvent(cmd, "added", events, len(events)-1)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&start, "start", "s", "", "`when` it starts, as a date or \"date HH:MM\" (required)")
	flags.StringVarP(&end, "end", "e", "", "`when` it ends, as a date, \"date HH:MM\", or HH:MM on the start date")
	flags.StringVarP(&location, "location", "l", "", "where the event takes place, as `text`")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project `name` to add the event to (repeatable)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context `name` to add the event to (repeatable)")
	flags.StringVar(&every, "every", "", "`rule` for how often to repeat, such as day, 2weeks or mon,wed")
	flags.StringVar(&until, "until", "", "last `date` the event can repeat on")
	flags.StringVar(&notes, "notes", "", "notes about the event, as `text`")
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
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			first, err := cli.ParseDate(from)
			if err != nil {
				return fmt.Errorf("--from: %w", err)
			}
			last := first.AddDate(0, 0, 6)
			if to != "" {
				if last, err = cli.ParseDate(to); err != nil {
					return fmt.Errorf("--to: %w", err)
				}
				if last.Before(first) {
					return errors.New("--to can't be before --from")
				}
			}
			wantProjects, err := cli.ParseNames("+", projects)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			wantContexts, err := cli.ParseNames("@", contexts)
			if err != nil {
				return fmt.Errorf("--context: %w", err)
			}

			events, err := load()
			if err != nil {
				return err
			}
			found := calendartxt.Between(events, midnight(first), midnight(last.AddDate(0, 0, 1)))
			found = slices.DeleteFunc(found, func(o calendartxt.Occurrence) bool {
				return !cli.MatchesAny(o.Projects, wantProjects) || !cli.MatchesAny(o.Contexts, wantContexts)
			})

			if asJSON {
				items := []eventJSON{}
				for _, o := range found {
					items = append(items, newEventJSON(o, events[o.Index]))
				}
				return cli.WriteJSON(cmd.OutOrStdout(), items)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, o := range found {
				date, clock := formatWhen(o.Event)
				fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", o.Index+1, date, clock, summary(o.Event))
			}
			return w.Flush()
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&from, "from", "today", "first `date` to list")
	flags.StringVar(&to, "to", "", "last `date` to list (default 6 days after --from)")
	flags.StringArrayVarP(&projects, "project", "P", nil, "only list events in the project with this `name` (repeatable, matches any)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "only list events in the context with this `name` (repeatable, matches any)")
	flags.BoolVar(&asJSON, "json", false, "print events as JSON")
	return cmd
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
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().NFlag() == 0 {
				return errors.New("nothing to change, use flags to say what to edit")
			}
			events, err := load()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(events), "event")
			if err != nil {
				return err
			}
			e := &events[indexes[0]]

			changed := cmd.Flags().Changed
			var newStart, newEnd *string
			if changed("start") {
				newStart = &start
			}
			if changed("end") {
				newEnd = &end
			}
			if newStart != nil || newEnd != nil {
				if *e, err = reschedule(*e, newStart, newEnd); err != nil {
					return err
				}
			}
			if changed("description") {
				if e.Description = strings.Join(strings.Fields(description), " "); e.Description == "" {
					return errors.New("--description: can't be empty")
				}
			}
			if changed("location") {
				e.Location = location
			}
			if changed("notes") {
				e.Notes = notes
			}
			if changed("project") {
				names, err := cli.ParseNames("+", projects)
				if err != nil {
					return fmt.Errorf("--project: %w", err)
				}
				e.Projects = cli.ReplaceNames(e.Projects, names)
			}
			if changed("context") {
				names, err := cli.ParseNames("@", contexts)
				if err != nil {
					return fmt.Errorf("--context: %w", err)
				}
				e.Contexts = cli.ReplaceNames(e.Contexts, names)
			}
			if changed("every") {
				if err := setEvery(e, every); err != nil {
					return err
				}
			}
			if changed("until") {
				if err := setUntil(e, until); err != nil {
					return err
				}
			}
			if err := save(events); err != nil {
				return err
			}
			logEvent(cmd, "edited", events, indexes[0])
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&description, "description", "", "new description `text`")
	flags.StringVarP(&start, "start", "s", "", "`when` it starts, as a date or \"date HH:MM\"")
	flags.StringVarP(&end, "end", "e", "", "`when` it ends, as a date, \"date HH:MM\", or HH:MM on the start date, or \"\" to remove it")
	flags.StringVarP(&location, "location", "l", "", "new location `text`, or \"\" to remove it")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project `name` to replace the projects with (repeatable), or \"\" to remove them")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context `name` to replace the contexts with (repeatable), or \"\" to remove them")
	flags.StringVar(&every, "every", "", "new `rule` for how often to repeat, such as day, 2weeks or mon,wed, or \"\" to stop repeating")
	flags.StringVar(&until, "until", "", "last `date` the event can repeat on, or \"\" for no end")
	flags.StringVar(&notes, "notes", "", "new notes `text`, or \"\" to remove them")
	return cmd
}

func newRemoveCommand() *cobra.Command {
	var date string
	cmd := &cobra.Command{
		Use:     "remove <number>...",
		Aliases: []string{"rm"},
		Short:   "Remove events, including all of their repeats",
		Example: `  planner events remove 5 --date 2027-02-02`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			skip := cmd.Flags().Changed("date")
			if skip && len(args) > 1 {
				return errors.New("--date can only be used with one event")
			}
			events, err := load()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(events), "event")
			if err != nil {
				return err
			}
			if skip {
				return skipOccurrence(cmd, events, indexes[0], date)
			}

			// Without the event they belong to, replaced occurrences would be
			// left behind as events of their own.
			for _, i := range indexes {
				if events[i].ID == "" || !events[i].Replaces.IsZero() {
					continue
				}
				for j, e := range events {
					if e.ID == events[i].ID && !e.Replaces.IsZero() {
						indexes = append(indexes, j)
					}
				}
			}
			slices.Sort(indexes)
			indexes = slices.Compact(indexes)

			var kept []calendartxt.Event
			for i, e := range events {
				if !slices.Contains(indexes, i) {
					kept = append(kept, e)
				}
			}
			if err := save(kept); err != nil {
				return err
			}
			for _, i := range indexes {
				logEvent(cmd, "removed", events, i)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "only skip the occurrence on this `date` (takes one number)")
	return cmd
}

// skipOccurrence makes a repeating event skip its occurrence on a date.
func skipOccurrence(cmd *cobra.Command, events []calendartxt.Event, i int, date string) error {
	day, err := cli.ParseDate(date)
	if err != nil {
		return fmt.Errorf("--date: %w", err)
	}
	e := &events[i]
	if e.Repeat == nil && len(e.Also) == 0 {
		return fmt.Errorf("event %d doesn't repeat, remove it without --date", i+1)
	}
	from, to := midnight(day), midnight(day.AddDate(0, 0, 1))
	found := false
	for _, o := range calendartxt.Between(events, from, to) {
		if o.Index == i && !o.Start.Before(from) {
			// Except has dates in the event's own time zone.
			e.Except = append(e.Except, utcDate(o.Start))
			found = true
		}
	}
	if !found {
		return fmt.Errorf("event %d has no occurrence on %s", i+1, cli.FormatDate(day))
	}
	if err := save(events); err != nil {
		return err
	}
	logEvent(cmd, "skipped "+cli.FormatDate(day), events, i)
	return nil
}

func logEvent(cmd *cobra.Command, message string, events []calendartxt.Event, i int) {
	log.FromContext(cmd.Context()).Info(message, "number", i+1, "event", events[i].Raw())
}

// setEvery replaces the rule that e repeats by, but keeps when it ends.
func setEvery(e *calendartxt.Event, every string) error {
	if every == "" {
		e.Repeat = nil
		return nil
	}
	if strings.ContainsAny(every, " \t\n\"") {
		return fmt.Errorf("--every: invalid rule %q, want one like week, 2weeks or mon,wed", every)
	}
	parsed, err := calendartxt.ParseEvent("2000-01-01 event every:"+every, time.Local)
	if err != nil {
		return fmt.Errorf("--every: %w", err)
	}
	if e.Repeat != nil {
		parsed.Repeat.Count, parsed.Repeat.Until = e.Repeat.Count, e.Repeat.Until
	}
	e.Repeat = parsed.Repeat
	return nil
}

func setUntil(e *calendartxt.Event, until string) error {
	if e.Repeat == nil {
		if until == "" {
			return nil
		}
		return errors.New("--until: the event doesn't repeat, use --every as well")
	}
	e.Repeat.Count, e.Repeat.Until = 0, time.Time{}
	if until == "" {
		return nil
	}
	date, err := cli.ParseDate(until)
	if err != nil {
		return fmt.Errorf("--until: %w", err)
	}
	if date.Before(utcDate(e.Start)) {
		return errors.New("--until: can't be before the event starts")
	}
	e.Repeat.Until = date
	return nil
}

// midnight returns the start of a date in local time.
func midnight(date time.Time) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// formatWhen formats an occurrence's date and time of day, in local time.
func formatWhen(e calendartxt.Event) (date, clock string) {
	const day = "Mon 2006-01-02"
	if e.AllDay {
		date = e.Start.Format(day)
		if !e.End.IsZero() && !e.End.Equal(e.Start) {
			date += " to " + e.End.Format(day)
		}
		return date, "all day"
	}
	start := e.Start.Local()
	date, clock = start.Format(day), start.Format("15:04")
	if !e.End.IsZero() {
		end := e.End.Local()
		clock += "-" + end.Format("15:04")
		if days := int(utcDate(end).Sub(utcDate(start)).Hours() / 24); days > 0 {
			clock += fmt.Sprintf(" (+%dd)", days)
		}
	}
	return date, clock
}

// summary describes an event on one line, without its less common attributes.
func summary(e calendartxt.Event) string {
	words := []string{e.Summary()}
	if e.Location != "" {
		words = append(words, "("+strings.Join(strings.Fields(e.Location), " ")+")")
	}
	if e.Status == calendartxt.Tentative || e.Status == calendartxt.Cancelled {
		words = append(words, "["+string(e.Status)+"]")
	}
	return strings.Join(words, " ")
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
