// Package sync implements the "planner sync" command.
package sync

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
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
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			link, changes, err := planner.Sync(cmd.Context(), dryRun)
			showChanges(cmd, changes, dryRun)
			if err != nil {
				return err
			}
			showSynced(cmd, link, changes, dryRun)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show what would change without changing it")
	cmd.AddCommand(newLoginCommand(), newLogoutCommand(), newLinkCommand(), newInviteCommand(), newJoinCommand())
	return cmd
}

// showChanges tells about the changes that the user may need to look at, which is all
// of them in a dry run. The others are logged.
func showChanges(cmd *cobra.Command, changes []planner.SyncedChange, dryRun bool) {
	for _, c := range changes {
		noun := strings.TrimSuffix(c.Kind, "s")
		text := planner.ItemText(c.Kind, c.Item.Text)
		direction := "receive"
		if c.Sent {
			direction = "send"
		}
		switch {
		case c.Op == syncer.Copy:
			cli.Warn(cmd, "Changed here and elsewhere, keeping both versions of the %s: %s", noun, text)
		case dryRun:
			cli.Info(cmd, "Would %s %s %s: %s", direction, opNames[c.Op], noun, text)
		default:
			log.FromContext(cmd.Context()).Debug("synced", "direction", direction, "change", string(c.Op), noun, text)
		}
	}
}

// opNames describe an item by what happened to it.
var opNames = map[syncer.Op]string{syncer.Create: "new", syncer.Update: "changed", syncer.Delete: "removed"}

// showSynced sums up the changes.
func showSynced(cmd *cobra.Command, link *planner.Link, changes []planner.SyncedChange, dryRun bool) {
	var sent, received int
	for _, c := range changes {
		switch {
		case c.Op == syncer.Copy: // which was shown already
		case c.Sent:
			sent++
		default:
			received++
		}
	}
	switch {
	case len(changes) == 0:
		cli.Success(cmd, "Already in sync with the space %q", link.Space.Name)
	case dryRun:
		cli.Info(cmd, "Dry run, nothing was changed in the space %q: %d to send, %d to receive", link.Space.Name, sent, received)
	default:
		cli.Success(cmd, "Synced with the space %q: %d sent, %d received", link.Space.Name, sent, received)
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
		Args:    command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			account, err := planner.Login(cmd.Context(), args[0], showLogin(cmd))
			if err != nil {
				return err
			}
			cli.Success(cmd, "Logged in to %s as %s", args[0], account)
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
		Args:    command.MaxArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var server string
			if len(args) > 0 {
				server = args[0]
			}
			server, err := planner.Logout(cmd.Context(), server)
			if revokeErr, ok := errors.AsType[*planner.RevokeError](err); ok {
				cli.Warn(cmd, "Logged out here only, remove this computer on %s too: %v", server, revokeErr.Err)
				return nil
			}
			if errors.Is(err, planner.ErrNotLoggedIn) { // without advice to log in
				if len(args) > 0 {
					return fmt.Errorf("not logged in to %s", args[0])
				}
				return errors.New("not logged in to a server")
			}
			if err != nil {
				return err
			}
			cli.Success(cmd, "Logged out of %s", server)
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
		Args:    command.MaxArgs(1),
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
			kind := "your existing space"
			if created {
				kind = "a new space"
			}
			cli.Success(cmd, "Linked to %s %q on %s", kind, link.Space.Name, link.Server)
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
