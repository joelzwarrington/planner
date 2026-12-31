// Package theme implements the "planner theme" command.
package theme

import (
	"errors"

	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

// NewCommand returns the "theme" command.
func NewCommand() *cobra.Command {
	var here, reset bool
	var names []string
	for _, t := range theme.All() {
		names = append(names, t.Name)
	}
	cmd := &cobra.Command{
		Use:   "theme [name]",
		Short: "Show or choose the colors",
		Long: `Show the themes, or choose the one to use for commands and the terminal UI.

Your choice is for all directories, unless you pass --here. A directory's own theme
is used instead of the one for all directories.`,
		Example: `  planner theme
  planner theme mono
  planner theme vivid --here
  planner theme --reset --here`,
		Args:              command.MaxArgs(1),
		ValidArgsFunction: cobra.FixedCompletions(names, cobra.ShellCompDirectiveNoFileComp),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case reset && len(args) > 0:
				return errors.New("--reset: can't be used with the name of a theme")
			case reset:
				if err := planner.SaveThemeName("", here); err != nil {
					return err
				}
				if here {
					cli.Success(cmd, "This directory no longer has its own theme")
				} else {
					cli.Success(cmd, "Theme reset to %s", theme.Default().Name)
				}
			case len(args) > 0:
				t, err := theme.Find(args[0])
				if err != nil {
					return err
				}
				if err := planner.SaveThemeName(t.Name, here); err != nil {
					return err
				}
				if here {
					cli.Success(cmd, "Theme set to %s in this directory", t.Name)
				} else {
					cli.Success(cmd, "Theme set to %s", t.Name)
				}
			case here:
				return errors.New("--here: needs the name of a theme, or --reset")
			default:
				return list(cmd)
			}
			if here {
				return nil
			}
			if own, isOwn, err := planner.ThemeName(); err == nil && isOwn {
				cli.Info(cmd, "This directory has its own theme, %s, use \"planner theme --reset --here\" to remove it", own)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&here, "here", false, "only change the theme of this directory")
	cmd.Flags().BoolVar(&reset, "reset", false, "remove your choice of theme")
	return cmd
}

// list shows the themes, with a mark at the one that's used.
func list(cmd *cobra.Command) error {
	current, _ := theme.Load() // main tells about the error
	styles := cli.NewStyles(cmd.OutOrStdout())
	var rows [][]string
	for _, t := range theme.All() {
		mark := " "
		if t.Name == current.Name {
			mark = "*"
		}
		rows = append(rows, []string{mark, t.Name, styles.Muted(t.About)})
	}
	return cli.WriteRows(cmd.OutOrStdout(), rows)
}
