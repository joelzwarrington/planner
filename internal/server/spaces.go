package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
	_ "time/tzdata" // the server may not have time zones

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
)

const (
	shortDate = "Jan 2"
	dayDate   = "Mon, Jan 2"
	fullDate  = "Jan 2, 2006"
)

// inSpace is for pages about a space of the user who's signed in.
func (s *Server) inSpace(h memberHandler) handler {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
		return s.joined(h)(w, r, sess.UserID)
	})
}

// ownSpace is for pages about a space that only its owner can use.
func (s *Server) ownSpace(h memberHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
		return s.owned(h)(w, r, sess.UserID)
	}
}

func (s *Server) spacesPage(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	return s.renderSpaces(w, r, sess.UserID, http.StatusOK, "", "")
}

// renderSpaces lists the user's spaces. The name is for adding one, and message is
// an error with it, if any.
func (s *Server) renderSpaces(w http.ResponseWriter, r *http.Request, userID string, status int, name, message string) error {
	spaces, err := s.db.Spaces(r.Context(), userID)
	if err != nil {
		return err
	}
	return render(w, status, "spaces", page{
		Title:    "Spaces",
		SignedIn: true,
		Error:    message,
		Notice:   s.takeNotice(w, r),
		Menu:     &spaceMenu{Spaces: spaces},
		Data: struct {
			Spaces []api.Space
			Name   string
		}{spaces, name},
	})
}

func (s *Server) addSpace(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	fail := func(status int, message string) error {
		return s.renderSpaces(w, r, sess.UserID, status, r.PostFormValue("name"), message)
	}
	name, err := checkName(r.PostFormValue("name"))
	if err != nil {
		return fail(http.StatusBadRequest, fmt.Sprintf("The name must have 1 to %d characters.", maxName))
	}
	spaces, err := s.db.Spaces(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	// The CLI finds spaces by name, so it couldn't tell them apart.
	if slices.ContainsFunc(spaces, func(space api.Space) bool { return space.Name == name }) {
		return fail(http.StatusConflict, "You already have a space with that name.")
	}
	space, err := s.db.CreateSpace(r.Context(), sess.UserID, name)
	if errors.Is(err, db.ErrTooMany) {
		return fail(http.StatusForbidden, fmt.Sprintf("You can't have more than %d spaces.", db.MaxSpaces))
	}
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/spaces/"+url.PathEscape(space.ID), http.StatusSeeOther)
	return nil
}

// space returns a space of the user, and all of their spaces.
func (s *Server) space(ctx context.Context, userID, spaceID string) (api.Space, []api.Space, error) {
	spaces, err := s.db.Spaces(ctx, userID)
	if err != nil {
		return api.Space{}, nil, err
	}
	i := slices.IndexFunc(spaces, func(space api.Space) bool { return space.ID == spaceID })
	if i < 0 {
		return api.Space{}, nil, db.ErrNotFound
	}
	return spaces[i], spaces, nil
}

// now returns the time in the time zone of the browser.
func (s *Server) now(r *http.Request) time.Time { return time.Now().In(s.timeZone(r)) }

// timeZone returns the time zone of the browser, which a script puts in a cookie.
// Until it has, that's the server's.
func (s *Server) timeZone(r *http.Request) *time.Location {
	if c, err := r.Cookie("timezone"); err == nil && c.Value != "" {
		if loc, err := time.LoadLocation(c.Value); err == nil {
			return loc
		}
	}
	return time.Local
}

// formatDate leaves out the year if it's this one.
func formatDate(date, now time.Time) string { return planner.ShortDate(date, now) }
