package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"joelw.dev/planner/internal/api"
)

const (
	inviteLifetime = 7 * 24 * time.Hour
	maxMembers     = 50 // in a space
	maxInvites     = 50 // to a space that weren't used yet
)

// Member is a user who has access to a space.
type Member struct {
	ID, Name string
	Owner    bool
}

// Invite is a link to join a space, which works once.
type Invite struct {
	ID, CreatedAt, ExpiresAt string
}

// Invitation is what someone with an invite gets to see before they join.
type Invitation struct {
	Space  api.Space
	Member bool // whether they already have access
}

// Members returns the users with access to a space, starting with its owner.
func (db *DB) Members(ctx context.Context, spaceID string) ([]Member, error) {
	var members []Member
	err := db.span(ctx, "list members", func(ctx context.Context) error {
		rows, err := db.sql.QueryContext(ctx, `
			SELECT u.id, u.name, m.role = ? FROM members m JOIN users u ON u.id = m.user_id
			WHERE m.space_id = ? ORDER BY m.role != ?, u.name, u.id`, RoleOwner, spaceID, RoleOwner)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Member
			if err := rows.Scan(&m.ID, &m.Name, &m.Owner); err != nil {
				return err
			}
			members = append(members, m)
		}
		return rows.Err()
	})
	return members, err
}

// RemoveMember takes away a user's access to a space. It returns ErrNotFound for
// its owner, as nobody could manage it without them.
func (db *DB) RemoveMember(ctx context.Context, spaceID, userID string) error {
	return db.span(ctx, "remove member", func(ctx context.Context) error {
		res, err := db.sql.ExecContext(ctx, "DELETE FROM members WHERE space_id = ? AND user_id = ? AND role != ?", spaceID, userID, RoleOwner)
		return changedOne(res, err)
	})
}

// Invites returns the Invites to a space that still work.
func (db *DB) Invites(ctx context.Context, spaceID string) ([]Invite, error) {
	var invites []Invite
	err := db.span(ctx, "list invites", func(ctx context.Context) error {
		rows, err := db.sql.QueryContext(ctx, `
			SELECT id, created_at, expires_at FROM invites
			WHERE space_id = ? AND expires_at > ? ORDER BY created_at, id`, spaceID, now())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i Invite
			if err := rows.Scan(&i.ID, &i.CreatedAt, &i.ExpiresAt); err != nil {
				return err
			}
			invites = append(invites, i)
		}
		return rows.Err()
	})
	return invites, err
}

// CreateInvite returns the code of a new invite to a space, which isn't stored, and
// when it expires.
func (db *DB) CreateInvite(ctx context.Context, spaceID string) (code string, expires time.Time, err error) {
	code, expires = rand.Text(), time.Now().Add(inviteLifetime)
	err = db.tx(ctx, "create invite", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM invites WHERE expires_at <= ?", now()); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM invites WHERE space_id = ?", spaceID).Scan(&count); err != nil {
			return err
		}
		if count >= maxInvites {
			return fmt.Errorf("%w unused invites, remove some first", ErrTooMany)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO invites (hash, id, space_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)",
			hashToken(code), rand.Text(), spaceID, now(), formatTime(expires))
		return err
	})
	return code, expires, err
}

// RemoveInvite makes an invite to a space stop working.
func (db *DB) RemoveInvite(ctx context.Context, spaceID, id string) error {
	return db.span(ctx, "remove invite", func(ctx context.Context) error {
		res, err := db.sql.ExecContext(ctx, "DELETE FROM invites WHERE space_id = ? AND id = ?", spaceID, id)
		return changedOne(res, err)
	})
}

// findInvitation returns what an invite is for, or ErrNotFound if it doesn't work.
func findInvitation(ctx context.Context, q querier, code, userID string) (i Invitation, err error) {
	err = q.QueryRowContext(ctx, `
		SELECT s.id, s.name, u.name, EXISTS (SELECT 1 FROM members m WHERE m.space_id = s.id AND m.user_id = ?)
		FROM invites i JOIN spaces s ON s.id = i.space_id
		JOIN members o ON o.space_id = s.id AND o.role = ? JOIN users u ON u.id = o.user_id
		WHERE i.hash = ? AND i.expires_at > ?`,
		userID, RoleOwner, hashToken(code), now()).Scan(&i.Space.ID, &i.Space.Name, &i.Space.Owner, &i.Member)
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrNotFound
	}
	return i, err
}

// Invitation returns what an invite is for, or ErrNotFound if it doesn't work.
func (db *DB) Invitation(ctx context.Context, code, userID string) (i Invitation, err error) {
	err = db.span(ctx, "get invite", func(ctx context.Context) error {
		i, err = findInvitation(ctx, db.sql, code, userID)
		return err
	})
	return i, err
}

// Join uses up an invite to give a user access to its space, unless they already
// have it. It returns ErrNotFound if the invite doesn't work.
func (db *DB) Join(ctx context.Context, code, userID string) (spaceID string, err error) {
	err = db.tx(ctx, "join space", func(ctx context.Context, tx *sql.Tx) error {
		i, err := findInvitation(ctx, tx, code, userID)
		if err != nil {
			return err
		}
		spaceID = i.Space.ID
		if i.Member {
			return nil
		}
		var spaces, members int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FILTER (WHERE user_id = ?), count(*) FILTER (WHERE space_id = ?) FROM members WHERE user_id = ? OR space_id = ?",
			userID, spaceID, userID, spaceID).Scan(&spaces, &members); err != nil {
			return err
		}
		if spaces >= MaxSpaces {
			return fmt.Errorf("%w spaces, leave one first", ErrTooMany)
		}
		if members >= maxMembers {
			return fmt.Errorf("%w members in the space", ErrTooMany)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO members (space_id, user_id, role) VALUES (?, ?, ?)", spaceID, userID, RoleMember); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM invites WHERE hash = ?", hashToken(code))
		return err
	})
	return spaceID, err
}
