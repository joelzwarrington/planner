// Package tasks implements the "planner tasks" command.
package tasks

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/todotxt"
)

const file = "todo.txt"

// NewCommand returns the "tasks" command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tasks",
		Aliases: []string{"task"},
		Short:   "Manage tasks",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newAddCommand(),
		newListCommand(),
		newEditCommand(),
		newDoneCommand(),
		newUndoCommand(),
		newRemoveCommand(),
	)
	return cmd
}

func load() ([]todotxt.Task, error)   { return cli.Load(file, todotxt.Parse) }
func save(tasks []todotxt.Task) error { return cli.Save(file, tasks, todotxt.Write) }

func newAddCommand() *cobra.Command {
	var priority, due string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:   "add <text>...",
		Short: "Add a task",
		Long: `Add a task.

The text can include +projects, @contexts and key:value tags.`,
		Example: `  planner tasks add "Call Mom +Family @phone" -p A --due 2026-12-24`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tasks, err := load()
			if err != nil {
				return err
			}
			t := todotxt.ParseTask(strings.Join(args, " "))
			if t.CreatedOn.IsZero() {
				t.CreatedOn = cli.Today()
			}
			if priority != "" {
				if t.Priority, err = parsePriority(priority); err != nil {
					return err
				}
			}
			names, err := cli.ParseNames("+", projects)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			t.Projects = cli.AddNames(t.Projects, names)
			if names, err = cli.ParseNames("@", contexts); err != nil {
				return fmt.Errorf("--context: %w", err)
			}
			t.Contexts = cli.AddNames(t.Contexts, names)
			if due != "" {
				if err := setDue(&t, due); err != nil {
					return err
				}
			}
			tasks = append(tasks, t)
			if err := save(tasks); err != nil {
				return err
			}
			logTask(cmd, "added", tasks, len(tasks)-1)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&priority, "priority", "p", "", "priority `letter`, from A (highest) to Z")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project `name` to add the task to (repeatable)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context `name` to add the task to (repeatable)")
	flags.StringVarP(&due, "due", "d", "", "`date` the task is due")
	return cmd
}

func newListCommand() *cobra.Command {
	var all, done, asJSON bool
	var priority, due string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List tasks that aren't done",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			wantPriority := todotxt.NoPriority
			var err error
			if priority != "" {
				if wantPriority, err = parsePriority(priority); err != nil {
					return err
				}
			}
			var dueBy time.Time
			if due != "" {
				if dueBy, err = cli.ParseDate(due); err != nil {
					return fmt.Errorf("--due: %w", err)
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

			tasks, err := load()
			if err != nil {
				return err
			}
			var found []int
			for i, t := range tasks {
				if !all && t.Done != done ||
					wantPriority != todotxt.NoPriority && t.Priority != wantPriority ||
					!cli.MatchesAny(t.Projects, wantProjects) ||
					!cli.MatchesAny(t.Contexts, wantContexts) {
					continue
				}
				if !dueBy.IsZero() {
					date, err := time.Parse(time.DateOnly, t.Tags["due"])
					if err != nil || date.After(dueBy) {
						continue
					}
				}
				found = append(found, i)
			}

			if asJSON {
				items := []taskJSON{}
				for _, i := range found {
					items = append(items, newTaskJSON(i, tasks[i]))
				}
				return cli.WriteJSON(cmd.OutOrStdout(), items)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, i := range found {
				fmt.Fprintf(w, "%d\t%s\n", i+1, strings.ReplaceAll(tasks[i].Raw(), "\t", " "))
			}
			return w.Flush()
		},
	}
	flags := cmd.Flags()
	flags.BoolVarP(&all, "all", "a", false, "include completed tasks")
	flags.BoolVar(&done, "done", false, "list only completed tasks")
	flags.StringVarP(&priority, "priority", "p", "", "only list tasks with this priority `letter`")
	flags.StringArrayVarP(&projects, "project", "P", nil, "only list tasks in the project with this `name` (repeatable, matches any)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "only list tasks in the context with this `name` (repeatable, matches any)")
	flags.StringVar(&due, "due", "", "only list tasks due on or before this `date`")
	flags.BoolVar(&asJSON, "json", false, "print tasks as JSON")
	cmd.MarkFlagsMutuallyExclusive("all", "done")
	return cmd
}

func newEditCommand() *cobra.Command {
	var description, priority, due string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:     "edit <number>",
		Short:   "Edit a task",
		Example: `  planner tasks edit 2 --due tomorrow --priority ""`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().NFlag() == 0 {
				return errors.New("nothing to change, use flags to say what to edit")
			}
			tasks, err := load()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(tasks), "task")
			if err != nil {
				return err
			}
			t := &tasks[indexes[0]]

			changed := cmd.Flags().Changed
			if changed("description") {
				if t.Description = strings.Join(strings.Fields(description), " "); t.Description == "" {
					return errors.New("--description: can't be empty")
				}
			}
			if changed("priority") {
				t.Priority = todotxt.NoPriority
				if priority != "" {
					if t.Priority, err = parsePriority(priority); err != nil {
						return err
					}
				}
			}
			if changed("project") {
				names, err := cli.ParseNames("+", projects)
				if err != nil {
					return fmt.Errorf("--project: %w", err)
				}
				t.Projects = cli.ReplaceNames(t.Projects, names)
			}
			if changed("context") {
				names, err := cli.ParseNames("@", contexts)
				if err != nil {
					return fmt.Errorf("--context: %w", err)
				}
				t.Contexts = cli.ReplaceNames(t.Contexts, names)
			}
			if changed("due") {
				if due == "" {
					delete(t.Tags, "due")
				} else if err := setDue(t, due); err != nil {
					return err
				}
			}
			if err := save(tasks); err != nil {
				return err
			}
			logTask(cmd, "edited", tasks, indexes[0])
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&description, "description", "", "new description `text`")
	flags.StringVarP(&priority, "priority", "p", "", "new priority `letter`, from A (highest) to Z, or \"\" to remove it")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project `name` to replace the projects with (repeatable), or \"\" to remove them")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context `name` to replace the contexts with (repeatable), or \"\" to remove them")
	flags.StringVarP(&due, "due", "d", "", "new due `date`, or \"\" to remove it")
	return cmd
}

func newDoneCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "done <number>...",
		Short: "Mark tasks as done",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setDone(cmd, args, true)
		},
	}
}

func newUndoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "undo <number>...",
		Short: "Mark tasks as not done",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setDone(cmd, args, false)
		},
	}
}

func setDone(cmd *cobra.Command, args []string, done bool) error {
	tasks, err := load()
	if err != nil {
		return err
	}
	indexes, err := cli.ParseNumbers(args, len(tasks), "task")
	if err != nil {
		return err
	}
	message, unchanged := "marked as done", "already done, skipping"
	if !done {
		message, unchanged = "marked as not done", "not done, skipping"
	}
	var changed []int
	for _, i := range indexes {
		t := &tasks[i]
		if t.Done == done {
			logTask(cmd, unchanged, tasks, i)
			continue
		}
		t.Done, t.CompletedOn = done, time.Time{}
		if done {
			t.CompletedOn = cli.Today()
		}
		changed = append(changed, i)
	}
	if len(changed) == 0 {
		return nil
	}
	if err := save(tasks); err != nil {
		return err
	}
	for _, i := range changed {
		logTask(cmd, message, tasks, i)
	}
	return nil
}

func newRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <number>...",
		Aliases: []string{"rm"},
		Short:   "Remove tasks",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tasks, err := load()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(tasks), "task")
			if err != nil {
				return err
			}
			var kept []todotxt.Task
			for i, t := range tasks {
				if !slices.Contains(indexes, i) {
					kept = append(kept, t)
				}
			}
			if err := save(kept); err != nil {
				return err
			}
			for _, i := range indexes {
				logTask(cmd, "removed", tasks, i)
			}
			return nil
		},
	}
}

func logTask(cmd *cobra.Command, message string, tasks []todotxt.Task, i int) {
	log.FromContext(cmd.Context()).Info(message, "number", i+1, "task", tasks[i].Raw())
}

func parsePriority(s string) (todotxt.Priority, error) {
	if p := strings.ToUpper(s); len(p) == 1 && p[0] >= 'A' && p[0] <= 'Z' {
		return todotxt.Priority(p[0]), nil
	}
	return 0, fmt.Errorf("--priority: invalid priority %q, want a letter from A to Z", s)
}

func setDue(t *todotxt.Task, due string) error {
	date, err := cli.ParseDate(due)
	if err != nil {
		return fmt.Errorf("--due: %w", err)
	}
	t.Tags["due"] = cli.FormatDate(date)
	return nil
}

type taskJSON struct {
	Number      int               `json:"number"`
	Done        bool              `json:"done"`
	Priority    string            `json:"priority,omitempty"`
	CompletedOn string            `json:"completedOn,omitempty"`
	CreatedOn   string            `json:"createdOn,omitempty"`
	Description string            `json:"description"`
	Projects    []string          `json:"projects,omitempty"`
	Contexts    []string          `json:"contexts,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Raw         string            `json:"raw"`
}

func newTaskJSON(i int, t todotxt.Task) taskJSON {
	item := taskJSON{
		Number:      i + 1,
		Done:        t.Done,
		CompletedOn: cli.FormatDate(t.CompletedOn),
		CreatedOn:   cli.FormatDate(t.CreatedOn),
		Description: t.Description,
		Projects:    t.Projects,
		Contexts:    t.Contexts,
		Tags:        t.Tags,
		Raw:         t.Raw(),
	}
	if t.Priority != todotxt.NoPriority {
		item.Priority = string(rune(t.Priority))
	}
	return item
}
