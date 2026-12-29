package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"joelw.dev/planner/internal/api"
)

const (
	inviteLifetime = 7 * 24 * time.Hour
	maxMembers     = 50 // in a space
	maxInvites     = 50 // to a space that weren't used yet
)

// member is a user who has access to a space.
type member struct {
	ID, Name string
	Owner    bool
}

// invite is a link to join a space, which works once.
type invite struct {
	ID, CreatedAt, ExpiresAt string
}

// invitation is what someone with an invite gets to see before they join.
type invitation struct {
	Space  api.Space
	Member bool // whether they already have access
}

// members returns the users with access to a space, starting with its owner.
func (s *store) members(ctx context.Context, spaceID string) ([]member, error) {
	var members []member
	err := s.span(ctx, "list members", func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `
			SELECT u.id, u.name, m.role = ? FROM members m JOIN users u ON u.id = m.user_id
			WHERE m.space_id = ? ORDER BY m.role != ?, u.name, u.id`, roleOwner, spaceID, roleOwner)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m member
			if err := rows.Scan(&m.ID, &m.Name, &m.Owner); err != nil {
				return err
			}
			members = append(members, m)
		}
		return rows.Err()
	})
	return members, err
}

// removeMember takes away a user's access to a space. It returns errNotFound for
// its owner, as nobody could manage it without them.
func (s *store) removeMember(ctx context.Context, spaceID, userID string) error {
	return s.span(ctx, "remove member", func(ctx context.Context) error {
		res, err := s.db.ExecContext(ctx, "DELETE FROM members WHERE space_id = ? AND user_id = ? AND role != ?", spaceID, userID, roleOwner)
		return changedOne(res, err)
	})
}

// invites returns the invites to a space that still work.
func (s *store) invites(ctx context.Context, spaceID string) ([]invite, error) {
	var invites []invite
	err := s.span(ctx, "list invites", func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `
			SELECT id, created_at, expires_at FROM invites
			WHERE space_id = ? AND expires_at > ? ORDER BY created_at, id`, spaceID, now())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i invite
			if err := rows.Scan(&i.ID, &i.CreatedAt, &i.ExpiresAt); err != nil {
				return err
			}
			invites = append(invites, i)
		}
		return rows.Err()
	})
	return invites, err
}

// createInvite returns the code of a new invite to a space, which isn't stored, and
// when it expires.
func (s *store) createInvite(ctx context.Context, spaceID string) (code string, expires time.Time, err error) {
	code, expires = rand.Text(), time.Now().Add(inviteLifetime)
	err = s.tx(ctx, "create invite", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM invites WHERE expires_at <= ?", now()); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM invites WHERE space_id = ?", spaceID).Scan(&count); err != nil {
			return err
		}
		if count >= maxInvites {
			return fmt.Errorf("%w unused invites, remove some first", errTooMany)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO invites (hash, id, space_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)",
			hashToken(code), rand.Text(), spaceID, now(), formatTime(expires))
		return err
	})
	return code, expires, err
}

func (s *store) removeInvite(ctx context.Context, spaceID, id string) error {
	return s.span(ctx, "remove invite", func(ctx context.Context) error {
		res, err := s.db.ExecContext(ctx, "DELETE FROM invites WHERE space_id = ? AND id = ?", spaceID, id)
		return changedOne(res, err)
	})
}

// findInvitation returns what an invite is for, or errNotFound if it doesn't work.
func findInvitation(ctx context.Context, q querier, code, userID string) (i invitation, err error) {
	err = q.QueryRowContext(ctx, `
		SELECT s.id, s.name, u.name, EXISTS (SELECT 1 FROM members m WHERE m.space_id = s.id AND m.user_id = ?)
		FROM invites i JOIN spaces s ON s.id = i.space_id
		JOIN members o ON o.space_id = s.id AND o.role = ? JOIN users u ON u.id = o.user_id
		WHERE i.hash = ? AND i.expires_at > ?`,
		userID, roleOwner, hashToken(code), now()).Scan(&i.Space.ID, &i.Space.Name, &i.Space.Owner, &i.Member)
	if errors.Is(err, sql.ErrNoRows) {
		return i, errNotFound
	}
	return i, err
}

func (s *store) invitation(ctx context.Context, code, userID string) (i invitation, err error) {
	err = s.span(ctx, "get invite", func(ctx context.Context) error {
		i, err = findInvitation(ctx, s.db, code, userID)
		return err
	})
	return i, err
}

// join uses up an invite to give a user access to its space, unless they already
// have it. It returns errNotFound if the invite doesn't work.
func (s *store) join(ctx context.Context, code, userID string) (spaceID string, err error) {
	err = s.tx(ctx, "join space", func(ctx context.Context, tx *sql.Tx) error {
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
		if spaces >= maxSpaces {
			return fmt.Errorf("%w spaces, leave one first", errTooMany)
		}
		if members >= maxMembers {
			return fmt.Errorf("%w members in the space", errTooMany)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO members (space_id, user_id, role) VALUES (?, ?, ?)", spaceID, userID, roleMember); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM invites WHERE hash = ?", hashToken(code))
		return err
	})
	return spaceID, err
}

func spaceSettingsPath(spaceID string) string {
	return "/spaces/" + url.PathEscape(spaceID) + "/settings"
}

func (s *Server) spaceSettingsPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	return s.renderSpaceSettings(w, r, userID, spaceID, "")
}

// renderSpaceSettings shows who has access to a space, and its invites to the owner.
// The link is of an invite that was just made, if any, as it can't be shown again.
func (s *Server) renderSpaceSettings(w http.ResponseWriter, r *http.Request, userID, spaceID, link string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	members, err := s.store.members(r.Context(), spaceID)
	if err != nil {
		return err
	}
	var invites []invite
	owner := space.Owner == ""
	if owner {
		if invites, err = s.store.invites(r.Context(), spaceID); err != nil {
			return err
		}
	}
	return render(w, http.StatusOK, "spacesettings", page{
		Title:    "Space settings",
		SignedIn: true,
		Menu:     &spaceMenu{Current: space, Spaces: spaces, Settings: true},
		Data: struct {
			Space   api.Space
			Kind    string
			User    string // ID of who's looking
			Owner   bool   // whether that's the owner
			Members []member
			Invites []invite
			Link    string
		}{space, "settings", userID, owner, members, invites, link},
	})
}

func (s *Server) addInvite(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	code, _, err := s.store.createInvite(r.Context(), spaceID)
	if err != nil {
		return err
	}
	return s.renderSpaceSettings(w, r, userID, spaceID, api.InviteURL(s.config.URL, code))
}

// createInvite is like addInvite, but for the CLI. That can't use a passkey, so a
// token is enough.
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	code, expires, err := s.store.createInvite(r.Context(), spaceID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, api.Invite{Code: code, URL: api.InviteURL(s.config.URL, code), ExpiresAt: expires})
	return nil
}

// joinSpace is like join, but for the CLI.
func (s *Server) joinSpace(w http.ResponseWriter, r *http.Request, userID string) error {
	var req api.JoinRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	spaceID, err := s.store.join(r.Context(), req.Code, userID)
	if errors.Is(err, errNotFound) {
		return &statusError{status: http.StatusNotFound, message: "the invite expired, was removed or was already used, ask for a new one"}
	}
	if err != nil {
		return err
	}
	space, _, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, space)
	return nil
}

func (s *Server) removeInvite(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	if err := s.store.removeInvite(r.Context(), spaceID, r.PostFormValue("id")); err != nil {
		return err
	}
	http.Redirect(w, r, spaceSettingsPath(spaceID), http.StatusSeeOther)
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	if err := s.store.removeMember(r.Context(), spaceID, r.PostFormValue("id")); err != nil {
		return err
	}
	http.Redirect(w, r, spaceSettingsPath(spaceID), http.StatusSeeOther)
	return nil
}

// leave is for members to remove themselves.
func (s *Server) leave(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	err := s.store.removeMember(r.Context(), spaceID, userID)
	if errors.Is(err, errNotFound) {
		return &statusError{status: http.StatusConflict, message: "you can't leave your own space"}
	}
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/spaces", http.StatusSeeOther)
	return nil
}

// joinPage shows which space an invite is for, before joining it.
func (s *Server) joinPage(w http.ResponseWriter, r *http.Request, sess *session) error {
	code := r.FormValue("code")
	i, err := s.store.invitation(r.Context(), code, sess.userID)
	if errors.Is(err, errNotFound) {
		return s.renderBadInvite(w)
	}
	if err != nil {
		return err
	}
	if i.Member {
		http.Redirect(w, r, "/spaces/"+url.PathEscape(i.Space.ID), http.StatusSeeOther)
		return nil
	}
	u, err := s.store.user(r.Context(), sess.userID)
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "join", page{
		Title:    "Join a space",
		SignedIn: true,
		Data: struct {
			Space         api.Space
			Account, Code string
		}{i.Space, u.name, code},
	})
}

func (s *Server) join(w http.ResponseWriter, r *http.Request, sess *session) error {
	spaceID, err := s.store.join(r.Context(), r.PostFormValue("code"), sess.userID)
	if errors.Is(err, errNotFound) {
		return s.renderBadInvite(w)
	}
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/spaces/"+url.PathEscape(spaceID), http.StatusSeeOther)
	return nil
}

func (s *Server) renderBadInvite(w http.ResponseWriter) error {
	return render(w, http.StatusNotFound, "message", page{
		Title:    "Invite not found",
		SignedIn: true,
		Data:     "This invite expired, was removed or was already used. Ask for a new one.",
	})
}
