package server

import (
	"errors"
	"net/http"
	"net/url"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
)

func spaceSettingsPath(spaceID string) string {
	return "/spaces/" + url.PathEscape(spaceID) + "/settings"
}

func (s *Server) spaceSettingsPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	return s.renderSpaceSettings(w, r, userID, spaceID, "")
}

// renderSpaceSettings shows who has access to a space, and its invites to the owner.
// The user's personal settings come after those.
// The link is of an invite that was just made, if any, as it can't be shown again.
func (s *Server) renderSpaceSettings(w http.ResponseWriter, r *http.Request, userID, spaceID, link string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	members, err := s.db.Members(r.Context(), spaceID)
	if err != nil {
		return err
	}
	var invites []db.Invite
	owner := space.Owner == ""
	if owner {
		if invites, err = s.db.Invites(r.Context(), spaceID); err != nil {
			return err
		}
	}
	personal, err := s.personalSettings(r, userID, spaceSettingsPath(spaceID))
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "spacesettings", page{
		Title:    "Space settings",
		SignedIn: true,
		Menu:     &spaceMenu{Current: space, Spaces: spaces, Settings: true},
		Data: struct {
			Space    api.Space
			Kind     string
			User     string // ID of who's looking
			Owner    bool   // whether that's the owner
			Members  []db.Member
			Invites  []db.Invite
			Link     string
			Personal personalSettings
		}{space, "settings", userID, owner, members, invites, link, personal},
	})
}

func (s *Server) addInvite(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	code, _, err := s.db.CreateInvite(r.Context(), spaceID)
	if err != nil {
		return err
	}
	return s.renderSpaceSettings(w, r, userID, spaceID, api.InviteURL(s.config.URL, code))
}

// createInvite is like addInvite, but for the CLI. That can't use a passkey, so a
// token is enough.
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	code, expires, err := s.db.CreateInvite(r.Context(), spaceID)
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
	spaceID, err := s.db.Join(r.Context(), req.Code, userID)
	if errors.Is(err, db.ErrNotFound) {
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
	if err := s.db.RemoveInvite(r.Context(), spaceID, r.PostFormValue("id")); err != nil {
		return err
	}
	http.Redirect(w, r, spaceSettingsPath(spaceID), http.StatusSeeOther)
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	if err := s.db.RemoveMember(r.Context(), spaceID, r.PostFormValue("id")); err != nil {
		return err
	}
	http.Redirect(w, r, spaceSettingsPath(spaceID), http.StatusSeeOther)
	return nil
}

// leave is for members to remove themselves.
func (s *Server) leave(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	err := s.db.RemoveMember(r.Context(), spaceID, userID)
	if errors.Is(err, db.ErrNotFound) {
		return &statusError{status: http.StatusConflict, message: "you can't leave your own space"}
	}
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/spaces", http.StatusSeeOther)
	return nil
}

// joinPage shows which space an invite is for, before joining it.
func (s *Server) joinPage(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	code := r.FormValue("code")
	i, err := s.db.Invitation(r.Context(), code, sess.UserID)
	if errors.Is(err, db.ErrNotFound) {
		return s.renderBadInvite(w)
	}
	if err != nil {
		return err
	}
	if i.Member {
		http.Redirect(w, r, "/spaces/"+url.PathEscape(i.Space.ID), http.StatusSeeOther)
		return nil
	}
	u, err := s.db.User(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "join", page{
		Title:    "Join a space",
		SignedIn: true,
		Data: struct {
			Space         api.Space
			Account, Code string
		}{i.Space, u.Name, code},
	})
}

func (s *Server) join(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	spaceID, err := s.db.Join(r.Context(), r.PostFormValue("code"), sess.UserID)
	if errors.Is(err, db.ErrNotFound) {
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
