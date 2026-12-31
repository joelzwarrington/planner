// Package tasks implements the "planner tasks" command.
package tasks

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// NewCommand returns the "tasks" command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tasks",
		Aliases: []string{"task"},
		Short:   "Manage tasks",
		Long:    "Manage tasks.\n\nWithout a command, this lists tasks that aren't done.",
		Args:    command.NoArgs,
	}
	list := newListCommand()
	cli.DefaultTo(cmd, list)
	cmd.AddCommand(
		newAddCommand(),
		list,
		newEditCommand(),
		newDoneCommand(),
		newUndoCommand(),
		newRemoveCommand(),
	)
	return cmd
}

func newAddCommand() *cobra.Command {
	var priority, due string
	var projects, contexts []string
	cmd := &cobra.Command{
		Use:     "add <text>...",
		Aliases: []string{"new"},
		Short:   "Add tasks",
		Long: `Add a task, or one for each line of stdin if the text is "-".

The text can include +projects, @contexts and key:value tags. With "-", blank
lines are skipped and flags apply to every task.`,
		Example: `  planner tasks add "Call Mom +Family @phone" -p A --due 2026-12-24
  planner tasks add - --project Launch < ideas.txt`,
		Args: command.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fields := planner.TaskFields{
				Priority: cli.NonEmpty(priority),
				Projects: projects,
				Contexts: contexts,
				Due:      cli.NonEmpty(due),
			}
			var added []todotxt.Task
			if len(args) == 1 && args[0] == "-" {
				// This is before loading tasks, which could change while waiting for it.
				text, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("can't read stdin: %w", err)
				}
				if added, err = planner.NewTasks(string(text), fields, planner.Today()); err != nil {
					return cli.FlagError(err)
				}
			} else {
				t, err := planner.NewTask(strings.Join(args, " "), fields, planner.Today())
				if err != nil {
					return cli.FlagError(err)
				}
				added = append(added, t)
			}

			tasks, err := planner.LoadTasks()
			if err != nil {
				return err
			}
			if len(added) == 0 {
				cli.Info(cmd, "Nothing to add, stdin has no tasks")
				return nil
			}
			first := len(tasks)
			tasks = append(tasks, added...)
			if err := planner.SaveTasks(tasks); err != nil {
				return err
			}
			var indexes []int
			for i := first; i < len(tasks); i++ {
				indexes = append(indexes, i)
			}
			showTasks(cmd, "Added", tasks, indexes)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&priority, "priority", "p", "", "priority letter, from A (highest) to Z")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project name to add the task to (repeatable)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context name to add the task to (repeatable)")
	flags.StringVarP(&due, "due", "d", "", "date the task is due")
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
		Args:    command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			wantPriority := todotxt.NoPriority
			var err error
			if priority != "" {
				if wantPriority, err = planner.ParsePriority(priority); err != nil {
					return fmt.Errorf("--priority: %w", err)
				}
			}
			var dueBy time.Time
			if due != "" {
				if dueBy, err = planner.ParseDate(due); err != nil {
					return fmt.Errorf("--due: %w", err)
				}
			}
			wantProjects, err := planner.ParseNames("+", projects)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			wantContexts, err := planner.ParseNames("@", contexts)
			if err != nil {
				return fmt.Errorf("--context: %w", err)
			}

			tasks, err := planner.LoadTasks()
			if err != nil {
				return err
			}
			var found []int
			hidden := 0 // completed tasks that match but aren't listed
			for i, t := range tasks {
				if done && !t.Done ||
					wantPriority != todotxt.NoPriority && t.Priority != wantPriority ||
					!planner.MatchesAny(t.Projects, wantProjects) ||
					!planner.MatchesAny(t.Contexts, wantContexts) {
					continue
				}
				if !dueBy.IsZero() {
					date, ok := planner.Due(t)
					if !ok || date.After(dueBy) {
						continue
					}
				}
				if t.Done && !all && !done {
					hidden++
					continue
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
			styles := cli.NewStyles(cmd.OutOrStdout())
			var rows [][]string
			for _, i := range found {
				rows = append(rows, taskRow(styles, tasks, i))
			}
			if err := cli.WriteRows(cmd.OutOrStdout(), rows); err != nil {
				return err
			}
			if hidden > 0 {
				// This isn't a task, so keep it out of what scripts read.
				line := styles.Muted("✓ " + cli.Count(hidden, "completed task"))
				if len(found) > 0 {
					line = "\n" + line
				}
				_, err = lipgloss.Fprintln(cmd.ErrOrStderr(), line)
			}
			return err
		},
	}
	flags := cmd.Flags()
	flags.BoolVarP(&all, "all", "a", false, "include completed tasks")
	flags.BoolVar(&done, "done", false, "list only completed tasks")
	flags.StringVarP(&priority, "priority", "p", "", "only list tasks with this priority letter")
	flags.StringArrayVarP(&projects, "project", "P", nil, "only list tasks in the project with this name (repeatable, matches any)")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "only list tasks in the context with this name (repeatable, matches any)")
	flags.StringVar(&due, "due", "", "only list tasks due on or before this date")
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
		Args:    command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cli.LocalFlagsChanged(cmd) {
				return errors.New("nothing to change, use flags to say what to edit, such as --due tomorrow")
			}
			tasks, err := planner.LoadTasks()
			if err != nil {
				return err
			}
			indexes, err := cli.ParseNumbers(args, len(tasks), "task")
			if err != nil {
				return err
			}
			var fields planner.TaskFields
			changed := cmd.Flags().Changed
			if changed("description") {
				fields.Description = &description
			}
			if changed("priority") {
				fields.Priority = &priority
			}
			if changed("project") {
				fields.Projects = projects
			}
			if changed("context") {
				fields.Contexts = contexts
			}
			if changed("due") {
				fields.Due = &due
			}
			if err := planner.EditTask(&tasks[indexes[0]], fields); err != nil {
				return cli.FlagError(err)
			}
			if err := planner.SaveTasks(tasks); err != nil {
				return err
			}
			showTasks(cmd, "Edited", tasks, indexes)
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&description, "description", "", "new description text")
	flags.StringVarP(&priority, "priority", "p", "", "new priority letter, from A (highest) to Z, or \"\" to remove it")
	flags.StringArrayVarP(&projects, "project", "P", nil, "project name to replace the projects with (repeatable), or \"\" to remove them")
	flags.StringArrayVarP(&contexts, "context", "c", nil, "context name to replace the contexts with (repeatable), or \"\" to remove them")
	flags.StringVarP(&due, "due", "d", "", "new due date, or \"\" to remove it")
	return cmd
}

func newDoneCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "done <number>...",
		Short: "Mark tasks as done",
		Args:  command.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setDone(cmd, args, true)
		},
	}
}

func newUndoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "undo <number>...",
		Short: "Mark tasks as not done",
		Args:  command.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setDone(cmd, args, false)
		},
	}
}

func setDone(cmd *cobra.Command, args []string, done bool) error {
	tasks, err := planner.LoadTasks()
	if err != nil {
		return err
	}
	indexes, err := cli.ParseNumbers(args, len(tasks), "task")
	if err != nil {
		return err
	}
	verb, state := "Completed", "already done"
	if !done {
		verb, state = "Reopened", "not done"
	}
	var changed []int
	var unchanged []cli.Changed
	styles := cli.NewStyles(cmd.ErrOrStderr())
	for _, i := range indexes {
		if !planner.SetDone(&tasks[i], done, planner.Today()) {
			title, _ := planner.TaskTitle(tasks[i])
			unchanged = append(unchanged, cli.Changed{
				Logged: fmt.Sprintf("Task '%s' is %s", title, state),
				Row:    taskRow(styles, tasks, i),
			})
			continue
		}
		changed = append(changed, i)
	}
	are := "are"
	if len(unchanged) == 1 {
		are = "is"
	}
	cli.InfoItems(cmd, unchanged, "%s %s %s", cli.Count(len(unchanged), "task"), are, state)
	if len(changed) == 0 {
		return nil
	}
	if err := planner.SaveTasks(tasks); err != nil {
		return err
	}
	showTasks(cmd, verb, tasks, changed)
	return nil
}

func newRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <number>... | <text>...",
		Aliases: []string{"rm"},
		Short:   "Remove tasks",
		Long: `Remove tasks by their numbers, or the one that matches the text.

The text can have any words of the task, which can be abbreviated. If multiple
tasks match, they're listed and none are removed.`,
		Example: `  planner tasks remove 2 3
  planner tasks remove call dentist`,
		Args: command.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tasks, err := planner.LoadTasks()
			if err != nil {
				return err
			}
			indexes, err := cli.FindItems(args, tasks, "task", planner.SearchTasks, planner.TaskText)
			if err != nil {
				return err
			}
			if err := planner.SaveTasks(planner.Remove(tasks, indexes)); err != nil {
				return err
			}
			showTasks(cmd, "Removed", tasks, indexes)
			return nil
		},
	}
}

// showTasks tells what was done to the tasks at indexes.
func showTasks(cmd *cobra.Command, verb string, tasks []todotxt.Task, indexes []int) {
	styles := cli.NewStyles(cmd.ErrOrStderr())
	var items []cli.Changed
	for _, i := range indexes {
		items = append(items, cli.Changed{Logged: planner.TaskLog(verb, tasks[i]), Row: taskRow(styles, tasks, i)})
	}
	cli.SuccessItems(cmd, items, "%s %s", verb, cli.Count(len(items), "task"))
}

// taskRow returns the row of a list for the task at index i.
func taskRow(styles cli.Styles, tasks []todotxt.Task, i int) []string {
	text := planner.TaskText(tasks[i])
	if tasks[i].Done {
		text = styles.Muted(text)
	} else {
		text = styles.Line(planner.TaskLine(), text)
	}
	return []string{styles.Number(i), text}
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
		CompletedOn: planner.FormatDate(t.CompletedOn),
		CreatedOn:   planner.FormatDate(t.CreatedOn),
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
