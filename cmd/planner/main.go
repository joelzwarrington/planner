// Command planner manages tasks and calendar events.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/log/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/events"
	"joelw.dev/planner/cmd/planner/initialize"
	"joelw.dev/planner/cmd/planner/logs"
	"joelw.dev/planner/cmd/planner/sync"
	"joelw.dev/planner/cmd/planner/tasks"
	themecmd "joelw.dev/planner/cmd/planner/theme"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
	"joelw.dev/planner/internal/tui"
)

func main() {
	// Commands get the logger with log.FromContext, to help with debugging. They tell
	// what they did with package cli instead. Both write to stderr, leaving stdout
	// for command output.
	logger := log.New(os.Stderr)
	ctx := log.WithContext(context.Background(), logger)
	cmd := newCommand()
	name := setUpLogFile(cmd, os.Args[1:])
	start := time.Now()
	colors, err := theme.Load()
	if err != nil {
		slog.Warn("Using the default theme: " + err.Error())
		logger.Warn("Using the default theme: " + err.Error())
	}
	if err := command.Execute(ctx, cmd, colors); err != nil {
		var attrs []any
		if name != "" {
			attrs = []any{"command", name} // as the error may not make it clear
		}
		slog.Error(command.Sentence(err), attrs...)
		os.Exit(1)
	}
	if name == "" {
		name = "planner"
	}
	slog.Debug(fmt.Sprintf("Finished `%s` in %s", name, time.Since(start).Round(time.Millisecond)))
}

// setUpLogFile makes package slog write to a file, for "planner logs". Unlike the
// logger for stderr, it also has what users are told, and is safe to use while the
// terminal UI is open.
//
// It returns the name of the command that args run, such as "tasks add", or nothing
// for planner itself. That leaves out the arguments, as an invite is secret.
func setUpLogFile(cmd *cobra.Command, args []string) (name string) {
	run, _, _ := cmd.Find(args) // the command itself if there's an error
	handler := planner.NewLogHandler()
	if run.Name() == "logs" { // it would show itself
		handler = slog.DiscardHandler
	}
	slog.SetDefault(slog.New(handler))
	_, name, _ = strings.Cut(run.CommandPath(), " ")
	return name
}

// logLevels are the values of --log-level. Fatal isn't one, as it would hide why
// a command failed.
var logLevels = []string{"debug", "info", "warn", "error"}

func newCommand() *cobra.Command {
	var logLevel string
	var showVersion bool
	version := newVersionCommand()
	cmd := &cobra.Command{
		Use:   "planner",
		Short: "Manage tasks and calendar events",
		Long:  "Manage tasks and calendar events.\n\nRun planner without a command to open the terminal UI.",
		Example: `  # Open the terminal UI
  planner

  # Create the files, with examples
  planner init

  # Add a task and an event
  planner tasks add "Call Mom +Family @phone" --due tomorrow
  planner events add "Team sync" --start "tomorrow 10:30" --every week

  # List tasks in a project
  planner tasks --project Family

  # Sync with your other computers
  planner sync`,
		Args:         command.NoArgs,
		SilenceUsage: true,
		// main shows the error instead.
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(logLevels, logLevel) {
				return fmt.Errorf("--log-level: invalid level %q, use debug, info, warn or error", logLevel)
			}
			level, err := log.ParseLevel(logLevel)
			if err != nil {
				return err
			}
			log.FromContext(cmd.Context()).SetLevel(level)
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				return version.RunE(cmd, args)
			}
			if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
				return tui.Run(cmd.Context())
			}
			return cmd.Help()
		},
	}

	cmd.Flags().BoolVarP(&showVersion, "version", "v", false, "show the version of planner")
	cmd.PersistentFlags().StringVar(&logLevel, "log-level", "info", "lowest level to log: "+strings.Join(logLevels, ", "))
	if err := cmd.RegisterFlagCompletionFunc("log-level", cobra.FixedCompletions(logLevels, cobra.ShellCompDirectiveNoFileComp)); err != nil {
		panic(err) // only if the flag doesn't exist
	}

	// Every command has a group, as help lists those without one first.
	addGroup(cmd, "Tasks and events", tasks.NewCommand(), events.NewCommand())
	addGroup(cmd, "This directory", initialize.NewCommand(), sync.NewCommand())
	addGroup(cmd, "Other", logs.NewCommand(), themecmd.NewCommand(), version)
	cmd.SetHelpCommandGroupID("Other")
	return cmd
}

// addGroup adds commands that help lists under a title.
func addGroup(cmd *cobra.Command, title string, subs ...*cobra.Command) {
	cmd.AddGroup(&cobra.Group{ID: title, Title: title})
	for _, sub := range subs {
		sub.GroupID = title
		cmd.AddCommand(sub)
	}
}

// newVersionCommand returns the "version" command, which --version runs too.
func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Show the version of planner",
		Args:  command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "planner version", planner.Version())
			return err
		},
	}
}
