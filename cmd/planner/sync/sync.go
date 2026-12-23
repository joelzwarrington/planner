// Package sync implements the "planner sync" command.
package sync

import (
	"errors"
	"fmt"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/syncer"
)

// NewCommand returns the "sync" command.
func NewCommand() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync the tasks and events in this directory",
		Long: `Sync the tasks and events in this directory.

This adds an id: tag to those without one. If something was changed both here and
elsewhere, both versions are kept.`,
		Example: `  planner sync login https://planner.example.com
  planner sync link
  planner sync`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			link, changes, err := planner.Sync(cmd.Context(), dryRun)
			logger := log.FromContext(cmd.Context())
			logChanges(logger, changes)
			if err != nil {
				return err
			}
			message := "synced"
			if dryRun {
				message = "dry run, nothing was changed"
			}
			logger.Info(message, "space", link.Space.Name, "changes", len(changes))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show what would change without changing it")
	cmd.AddCommand(newLoginCommand(), newLogoutCommand(), newLinkCommand(), newInviteCommand(), newJoinCommand())
	return cmd
}

func logChanges(logger *log.Logger, changes []planner.SyncedChange) {
	for _, c := range changes {
		text := planner.ItemText(c.Kind, c.Item.Text)
		if c.Op == syncer.Copy {
			logger.Warn("changed here and elsewhere, keeping both", c.Kind, text)
			continue
		}
		direction := "received"
		if c.Sent {
			direction = "sent"
		}
		logger.Info(direction, "change", string(c.Op), c.Kind, text)
	}
}

func newLoginCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "login <server>",
		Short: "Log in to a server with your browser",
		Long: `Log in to a server with your browser.

This opens a page where you sign in or sign up with a passkey, and approve this
computer. You can also open the link on another device, such as your phone.`,
		Example: `  planner sync login https://planner.example.com`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			account, err := planner.Login(cmd.Context(), args[0], showLogin(cmd))
			if err != nil {
				return err
			}
			log.FromContext(cmd.Context()).Info("logged in", "account", account, "server", args[0])
			return nil
		},
	}
}

// showLogin returns a function that shows the code and link of a login.
func showLogin(cmd *cobra.Command) func(code, link string) {
	return func(code, link string) {
		fmt.Fprintf(cmd.ErrOrStderr(), "Your code is %s\n\nApprove this computer if the page shows the same code:\n%s\n\n", code, link)
	}
}

func newLogoutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "logout [server]",
		Short: "Log out of a server",
		Long: `Log out of a server, which is the last one you logged in to by default.

Your tasks, events and links aren't affected. To sync again, log in again.`,
		Example: `  planner sync logout`,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var server string
			if len(args) > 0 {
				server = args[0]
			}
			server, err := planner.Logout(cmd.Context(), server)
			logger := log.FromContext(cmd.Context())
			if revokeErr, ok := errors.AsType[*planner.RevokeError](err); ok {
				logger.Warn("logged out here only, remove this computer on the website too", "server", server, "error", revokeErr.Err)
				return nil
			}
			if err != nil {
				return err
			}
			logger.Info("logged out", "server", server)
			return nil
		},
	}
}

func newLinkCommand() *cobra.Command {
	var replace bool
	cmd := &cobra.Command{
		Use:   "link [space]",
		Short: "Choose the space that this directory syncs with",
		Long: `Choose the space that this directory syncs with, which is "personal" by default.

Each space has its own tasks and events. It's created if you don't have one with
that name.`,
		Example: `  planner sync link work`,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			space := planner.DefaultSpace
			if len(args) > 0 {
				space = args[0]
			}
			client, server, err := planner.Connect("")
			if err != nil {
				return err
			}
			link, created, err := planner.LinkSpace(cmd.Context(), client, server, space, replace)
			if errors.Is(err, planner.ErrLinked) {
				return fmt.Errorf("%w, use --replace to add everything here to this one", err)
			}
			if err != nil {
				return loginError(err)
			}
			message := "linked to your existing space"
			if created {
				message = "linked to a new space"
			}
			log.FromContext(cmd.Context()).Info(message, "space", link.Space.Name, "server", link.Server)
			return nil
		},
	}
	cmd.Flags().BoolVar(&replace, "replace", false, "link to this space instead of the current one")
	return cmd
}

// loginError explains what to do if the user is no longer logged in.
func loginError(err error) error {
	if errors.Is(err, api.ErrUnauthorized) {
		return planner.ErrNotLoggedIn
	}
	return err
}
