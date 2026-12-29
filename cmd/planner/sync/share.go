package sync

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
)

func newInviteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "invite [space]",
		Short: "Invite someone to a space",
		Long: `Invite someone to a space, which is the one this directory syncs with by default.

This prints a link that works for one person. They'll be able to see and change
everything in the space. You can remove them, and unused invites, on the website.`,
		Example: `  planner sync invite
  planner sync invite work`,
		Args: command.MaxArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var name string
			if len(args) > 0 {
				name = args[0]
			}
			space, invite, err := planner.Invite(cmd.Context(), name)
			if err != nil {
				return loginError(err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), `Send this link to one person, to share the space %q. It works once, until %s:
%s

If they already use planner with this server, they can run:
planner sync join %s
`, space.Name, invite.ExpiresAt.Local().Format("Jan 2, 2006 15:04"), invite.URL, invite.Code)
			return nil
		},
	}
}

func newJoinCommand() *cobra.Command {
	var replace, yes bool
	cmd := &cobra.Command{
		Use:   "join <invite>",
		Short: "Join a space that someone invited you to",
		Long: `Join a space that someone invited you to, and sync this directory with it.

The invite is a link, or only its code if you're logged in to the server. With a
link, this logs you in first if needed.

If there are tasks or events here, it asks before sharing them with the space.`,
		Example: `  planner sync join "https://planner.example.com/join?code=K7Q2M4XWPB3NHT6RZC5VDJ2LFS"
  planner sync join K7Q2M4XWPB3NHT6RZC5VDJ2LFS`,
		Args: command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			linkedError := fmt.Errorf("%w, run this in another directory, or use --replace to share everything here with the new one", planner.ErrLinked)
			if planner.Linked() && !replace {
				return linkedError
			}
			if !yes {
				if err := confirmSharing(cmd); err != nil {
					return err
				}
			}
			var link *planner.Link
			err := withLogin(cmd, func(ctx context.Context, show showLogin) (err error) {
				link, err = planner.Join(ctx, args[0], replace, show)
				return err
			})
			if errors.Is(err, planner.ErrLinked) {
				return linkedError
			}
			if err != nil {
				return err
			}
			cli.Success(cmd, "Joined and linked to the space %q of %s on %s", link.Space.Name, link.Space.Owner, link.Server)
			_, changes, err := planner.Sync(cmd.Context(), false)
			showChanges(cmd, changes, false)
			if err != nil {
				return err
			}
			showSynced(cmd, link, changes, false)
			return nil
		},
	}
	cmd.Flags().BoolVar(&replace, "replace", false, "link to this space instead of the current one")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "share the tasks and events here without asking")
	return cmd
}

// confirmSharing asks whether to share what's in this directory, if anything. It
// returns an error unless the answer is yes.
func confirmSharing(cmd *cobra.Command) error {
	tasks, events, err := planner.CountItems()
	if err != nil || tasks+events == 0 {
		return err
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Everyone in the space will get what's in this directory (tasks: %d, events: %d). Continue? [y/N] ", tasks, events)
	answer, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n') // no answer means no
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("didn't join, run this in an empty directory to keep these to yourself, or use --yes to share them")
}
