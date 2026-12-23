package planner

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"joelw.dev/planner/internal/api"
)

// Invite creates an invite to one of the user's spaces, given its name or ID. If
// that's empty, it's the one that the current directory is linked to.
func Invite(ctx context.Context, space string) (api.Space, api.Invite, error) {
	link, err := LoadLink()
	if err != nil && (space == "" || !errors.Is(err, ErrNotLinked)) {
		return api.Space{}, api.Invite{}, err
	}
	if space == "" {
		space = link.Space.ID
	}
	server, spaces, err := DirectorySpaces(ctx)
	if err != nil {
		return api.Space{}, api.Invite{}, err
	}
	found, err := findSpace(spaces, space)
	if err != nil {
		return api.Space{}, api.Invite{}, err
	}
	if len(found) == 0 {
		return api.Space{}, api.Invite{}, fmt.Errorf("you don't have a space %q", space)
	}
	client, _, err := Connect(server)
	if err != nil {
		return api.Space{}, api.Invite{}, err
	}
	invite, err := client.CreateInvite(ctx, found[0].ID)
	return found[0], invite, err
}

// CountItems returns how many tasks and events are in the current directory. Files
// that don't exist have none.
func CountItems() (tasks, events int, err error) {
	missing := MissingFiles()
	if !slices.Contains(missing, TasksFile) {
		all, err := LoadTasks()
		if err != nil {
			return 0, 0, err
		}
		tasks = len(all)
	}
	if !slices.Contains(missing, EventsFile) {
		all, err := LoadEvents()
		if err != nil {
			return 0, 0, err
		}
		events = len(all)
	}
	return tasks, events, nil
}

// Join joins the space that an invite is for, given its code or link, and links the
// current directory to it, creating missing files. A code is for the last server that
// the user logged in to. With a link they're logged in if needed, for which show is
// like in [Login]. If the directory is already linked, it returns ErrLinked unless
// replace is set.
func Join(ctx context.Context, invite string, replace bool, show func(code, link string)) (*Link, error) {
	server, code, err := api.ParseInvite(invite)
	if err != nil {
		return nil, err
	}
	// An invite only works once, so check this before using it.
	if Linked() && !replace {
		return nil, ErrLinked
	}
	var space api.Space
	client, address, err := Connect(server)
	if err == nil {
		space, err = client.JoinSpace(ctx, code)
	}
	if errors.Is(err, ErrNotLoggedIn) || errors.Is(err, api.ErrUnauthorized) {
		if server == "" {
			return nil, fmt.Errorf("%w, or use the invite's link instead of its code", ErrNotLoggedIn)
		}
		if _, err := Login(ctx, server, show); err != nil {
			return nil, err
		}
		if client, address, err = Connect(server); err != nil {
			return nil, err
		}
		space, err = client.JoinSpace(ctx, code)
	}
	if err != nil {
		return nil, err
	}
	link, _, err := LinkSpace(ctx, client, address, space.ID, replace)
	if err != nil {
		return nil, fmt.Errorf("you joined the space %q, but linking to it failed: %w", space.Name, err)
	}
	for _, name := range MissingFiles() {
		if _, err := InitFile(name, false); err != nil {
			return link, err
		}
	}
	return link, nil
}
