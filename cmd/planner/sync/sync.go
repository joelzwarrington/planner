// Package sync implements the "planner sync" command.
package sync

import (
	"errors"
	"fmt"
	"os"
	"text/tabwriter"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/syncer"
)

// NewCommand returns the "sync" command. By itself, it does the same as its "run"
// subcommand.
func NewCommand() *cobra.Command {
	cmd := newRunCommand()
	cmd.Use = "sync"
	cmd.Example = `  planner sync login https://planner.example.com
  planner sync link personal
  planner sync`
	cmd.AddCommand(
		newRunCommand(),
		newLoginCommand(),
		newLinkCommand(),
		newSpacesCommand(),
		newKeysCommand(),
	)
	return cmd
}

func newLoginCommand() *cobra.Command {
	var opts planner.LoginOptions
	cmd := &cobra.Command{
		Use:   "login <server>",
		Short: "Log in to a server with your SSH key",
		Long: `Log in to a server with your SSH key.

If the key is new to the server, this creates an account. To use an account from
another computer, first add this computer's key there with "planner sync keys add".`,
		Example: `  planner sync login https://planner.example.com`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			created, err := planner.Login(cmd.Context(), args[0], opts, cmd.ErrOrStderr())
			if errors.Is(err, planner.ErrInsecure) {
				return fmt.Errorf("%w, use --insecure to log in anyway", err)
			}
			if err != nil {
				return err
			}
			message := "signed in to your existing account"
			if created {
				message = "created a new account"
			}
			log.FromContext(cmd.Context()).Info(message, "server", args[0])
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&opts.Key, "key", "k", "", "SSH key `file` (default is the first one in ~/.ssh)")
	flags.StringVar(&opts.Code, "code", "", "signup `code`, which some servers need to create an account")
	flags.BoolVar(&opts.Insecure, "insecure", false, "allow a server without HTTPS")
	return cmd
}

func newSpacesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "spaces",
		Aliases: []string{"space"},
		Short:   "Manage spaces, which each have their own tasks and events",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	var asJSON bool
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your spaces",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := planner.Connect("")
			if err != nil {
				return err
			}
			spaces, err := client.Spaces(cmd.Context())
			if err != nil {
				return loginError(err)
			}
			if asJSON {
				return cli.WriteJSON(cmd.OutOrStdout(), spaces)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, s := range spaces {
				fmt.Fprintf(w, "%s\t%s\n", s.Name, s.ID)
			}
			return w.Flush()
		},
	}
	list.Flags().BoolVar(&asJSON, "json", false, "print spaces as JSON")
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Add a space",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := planner.Connect("")
			if err != nil {
				return err
			}
			space, err := client.CreateSpace(cmd.Context(), args[0])
			if err != nil {
				return loginError(err)
			}
			log.FromContext(cmd.Context()).Info("added", "space", space.Name, "id", space.ID)
			return nil
		},
	}
	cmd.AddCommand(list, add)
	return cmd
}

func newLinkCommand() *cobra.Command {
	var replace bool
	cmd := &cobra.Command{
		Use:     "link <space>",
		Short:   "Choose the space that this directory syncs with",
		Example: `  planner sync link personal`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, server, err := planner.Connect("")
			if err != nil {
				return err
			}
			link, err := planner.LinkSpace(cmd.Context(), client, server, args[0], replace)
			if errors.Is(err, planner.ErrLinked) {
				return fmt.Errorf("%w, use --replace to add everything here to this one", err)
			}
			if err != nil {
				return loginError(err)
			}
			log.FromContext(cmd.Context()).Info(`linked, run "planner sync" to sync`, "space", link.Space.Name, "server", link.Server)
			return nil
		},
	}
	cmd.Flags().BoolVar(&replace, "replace", false, "link to this space instead of the current one")
	return cmd
}

func newRunCommand() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Sync the tasks and events in this directory",
		Long: `Sync the tasks and events in this directory.

This adds an id: tag to those without one. If something was changed both here and
elsewhere, both versions are kept.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			link, err := planner.LoadLink()
			if err != nil {
				return err
			}
			client, _, err := planner.Connect(link.Server)
			if err != nil {
				return err
			}
			changes, err := link.Sync(cmd.Context(), client, dryRun)
			logger := log.FromContext(cmd.Context())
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
			if err != nil {
				return loginError(err)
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
	return cmd
}

func newKeysCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "keys",
		Aliases: []string{"key"},
		Short:   "Manage the SSH keys that can log in to your account",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	cmd.AddCommand(&cobra.Command{
		Use:     "add <file>",
		Short:   "Add the public key of another computer",
		Example: `  planner sync keys add laptop.pub`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			if !planner.IsPublicKey(data) {
				return fmt.Errorf("%s isn't an SSH public key, its name usually ends with .pub", args[0])
			}
			client, _, err := planner.Connect("")
			if err != nil {
				return err
			}
			key, err := client.AddKey(cmd.Context(), string(data))
			if err != nil {
				return loginError(err)
			}
			log.FromContext(cmd.Context()).Info("added", "key", key.Fingerprint)
			return nil
		},
	})
	return cmd
}

// loginError explains what to do if the user is no longer logged in.
func loginError(err error) error {
	if errors.Is(err, api.ErrUnauthorized) {
		return planner.ErrNotLoggedIn
	}
	return err
}
