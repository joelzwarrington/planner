// Package syncer keeps a list of items the same as the one held by a remote
// service, when both can change between syncs.
//
// It has no knowledge of what the items are, or of how a service is reached,
// which is up to a [Provider].
package syncer

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

var (
	// ErrConflict is returned by a [Provider] when an item isn't at the expected
	// revision.
	ErrConflict = errors.New("the item was changed by someone else")
	// ErrUnknownCursor is returned by a [Provider] that can't tell what changed
	// since a cursor, such as after it was restored from a backup.
	ErrUnknownCursor = errors.New("unknown cursor")
)

// Item is something that is synced.
type Item struct {
	ID string `json:"id"`
	// Revision identifies this version of the item. It's chosen by the provider,
	// which must never use it for another version, and is empty if the item has
	// yet to be stored there.
	Revision string `json:"revision"`
	Text     string `json:"text"`
}

// Changes are the differences since a cursor.
type Changes struct {
	Items   []Item   `json:"items"`   // new and updated items
	Deleted []string `json:"deleted"` // IDs
	Cursor  string   `json:"cursor"`  // for getting later changes; never empty
}

// Provider is a service that holds items.
type Provider interface {
	// Changes returns what changed since a cursor, or all items if it's empty. It
	// may include changes that were already returned or that the caller made. It
	// returns [ErrUnknownCursor] if it doesn't know the cursor.
	Changes(ctx context.Context, cursor string) (Changes, error)
	// Put replaces the revision of an item, or creates it if Revision is empty,
	// including when it was deleted before. It returns the item as stored, or
	// [ErrConflict].
	Put(ctx context.Context, item Item) (Item, error)
	// Delete deletes the revision of an item, or returns [ErrConflict].
	Delete(ctx context.Context, id, revision string) error
}

// State is what was the same on both sides after the last sync. The zero value
// is for a first sync.
type State struct {
	Cursor string          `json:"cursor"`
	Items  map[string]Item `json:"items"` // by ID
}

// Op is what a [Change] did.
type Op string

const (
	Create Op = "create"
	Update Op = "update"
	Delete Op = "delete"
	// Copy is the local version of an item that both sides changed. It's kept as
	// an item of its own.
	Copy Op = "copy"
)

// Change is a difference that was synced.
type Change struct {
	Op   Op
	Sent bool // made by the provider, and not locally
	Item Item // for Delete, the last synced version
}

// Options configure [Sync].
type Options struct {
	// Copy returns a copy of an item that both sides changed, with an ID that
	// isn't taken. Copies of equal items should get the same ID where possible,
	// so that syncing from several places doesn't create several copies.
	Copy func(item Item, taken func(id string) bool) (Item, error)
	// DryRun finds the changes without sending any.
	DryRun bool
}

// Result is the outcome of [Sync].
type Result struct {
	// Items are the local items after syncing. Existing ones keep their order.
	Items   []Item
	State   State
	Changes []Change
}

// maxRounds limits how often to retry when the items keep changing remotely.
const maxRounds = 10

// Sync syncs the local items, which must have unique IDs, with p.
//
// If both sides changed an item, the remote version is kept along with a copy of
// the local one. If one side changed it and the other deleted it, the change is
// kept.
//
// The result is valid even if there is an error, and has what was synced before
// it. The caller must store Items before State: if only Items are stored it's
// safe to sync again, but if only State is, new items would seem to have been
// deleted.
func Sync(ctx context.Context, p Provider, local []Item, state State, opts Options) (Result, error) {
	s := &session{
		provider: p,
		opts:     opts,
		ordered:  make(map[string]bool),
		local:    make(map[string]string),
		base:     make(map[string]Item),
		cursor:   state.Cursor,
	}
	maps.Copy(s.base, state.Items)
	for _, item := range local {
		if _, exists := s.local[item.ID]; exists || item.ID == "" {
			return Result{Items: local, State: state}, fmt.Errorf("item has a missing or duplicate ID %q", item.ID)
		}
		s.setLocal(item)
	}
	err := s.run(ctx)
	return s.result(), err
}

type session struct {
	provider Provider
	opts     Options

	order   []string          // of the IDs in local, along with deleted ones
	ordered map[string]bool   // the IDs in order
	local   map[string]string // text by ID
	base    map[string]Item   // last synced items by ID
	cursor  string
	changes []Change
}

func (s *session) run(ctx context.Context) error {
	for range maxRounds {
		if err := s.pull(ctx); err != nil {
			return err
		}
		// Getting the changes again after sending some moves the cursor past them.
		// Otherwise it could still be known by a service that lost them.
		sent, err := s.push(ctx)
		if err != nil || !sent || s.opts.DryRun {
			return err
		}
	}
	return errors.New("the items keep changing, try again later")
}

// pull gets the remote changes and merges them. Afterwards, what's left to send
// is what differs between base and local.
func (s *session) pull(ctx context.Context) error {
	full := s.cursor == ""
	changes, err := s.provider.Changes(ctx, s.cursor)
	if errors.Is(err, ErrUnknownCursor) && !full {
		full = true
		changes, err = s.provider.Changes(ctx, "")
	}
	if err != nil {
		return err
	}
	if changes.Cursor == "" {
		return errors.New("the provider returned an empty cursor")
	}

	if full {
		// Items may be missing because the service lost them, and not because
		// they were deleted, so any that are still here are created again.
		remote := make(map[string]bool)
		for _, item := range changes.Items {
			remote[item.ID] = true
		}
		maps.DeleteFunc(s.base, func(id string, _ Item) bool { return !remote[id] })
	} else {
		for _, id := range changes.Deleted {
			s.mergeDeleted(id)
		}
	}
	for _, item := range changes.Items {
		if err := s.merge(item, full); err != nil {
			return err
		}
	}
	s.cursor = changes.Cursor
	return nil
}

func (s *session) mergeDeleted(id string) {
	base, synced := s.base[id]
	delete(s.base, id)
	if text, exists := s.local[id]; exists && synced && text == base.Text {
		delete(s.local, id)
		s.record(Delete, false, base)
	}
}

func (s *session) merge(remote Item, full bool) error {
	text, exists := s.local[remote.ID]
	base, synced := s.base[remote.ID]
	switch {
	case exists && text == remote.Text:
		// The same on both sides.
	case synced && base.Revision == remote.Revision:
		return nil // only changed here
	case !exists:
		s.setLocal(remote)
		s.record(Create, false, remote)
	case synced && text == base.Text && !full:
		s.setLocal(remote)
		s.record(Update, false, remote)
	default:
		// Without a known cursor, the remote version may be older than ours, so
		// that's a conflict too.
		item, err := s.opts.Copy(Item{ID: remote.ID, Text: text}, func(id string) bool {
			_, isLocal := s.local[id]
			_, isBase := s.base[id]
			return isLocal || isBase
		})
		if err != nil {
			return err
		}
		s.setLocal(remote)
		s.setLocal(item)
		s.record(Update, false, remote)
		s.record(Copy, false, item)
	}
	s.base[remote.ID] = remote
	return nil
}

// push sends the local changes, and reports whether there were any.
func (s *session) push(ctx context.Context) (sent bool, err error) {
	for _, id := range slices.Sorted(maps.Keys(s.base)) {
		if _, exists := s.local[id]; exists {
			continue
		}
		sent = true
		base := s.base[id]
		if !s.opts.DryRun {
			err := s.provider.Delete(ctx, id, base.Revision)
			if errors.Is(err, ErrConflict) {
				continue // resolved after getting the changes again
			}
			if err != nil {
				return sent, fmt.Errorf("deleting %q: %w", base.Text, err)
			}
		}
		delete(s.base, id)
		s.record(Delete, true, base)
	}
	for _, id := range s.order {
		text, exists := s.local[id]
		base, synced := s.base[id]
		if !exists || synced && text == base.Text {
			continue
		}
		sent = true
		item := Item{ID: id, Revision: base.Revision, Text: text}
		if !s.opts.DryRun {
			stored, err := s.provider.Put(ctx, item)
			if errors.Is(err, ErrConflict) {
				continue
			}
			if err != nil {
				return sent, fmt.Errorf("sending %q: %w", text, err)
			}
			item = stored
		}
		s.base[id] = item
		s.local[id] = item.Text
		if synced {
			s.record(Update, true, item)
		} else {
			s.record(Create, true, item)
		}
	}
	return sent, nil
}

func (s *session) setLocal(item Item) {
	if !s.ordered[item.ID] {
		s.ordered[item.ID] = true
		s.order = append(s.order, item.ID)
	}
	s.local[item.ID] = item.Text
}

func (s *session) record(op Op, sent bool, item Item) {
	s.changes = append(s.changes, Change{Op: op, Sent: sent, Item: item})
}

func (s *session) result() Result {
	r := Result{State: State{Cursor: s.cursor, Items: s.base}, Changes: s.changes}
	for _, id := range s.order {
		if text, exists := s.local[id]; exists {
			r.Items = append(r.Items, Item{ID: id, Revision: s.base[id].Revision, Text: text})
		}
	}
	return r
}
