package server

import (
	"errors"
	"fmt"
	"html/template"
	"image/color"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/theme"
)

// The cookie is for pages that are shown before signing in, and for users who
// chose a theme when it was only kept there.
const (
	themePreference = "theme"
	themeCookie     = "plannerd-theme"
	themeLifetime   = 365 * 24 * time.Hour
)

// browserTheme returns the theme that was last used in the browser, or the default
// one.
func (s *Server) browserTheme(r *http.Request) theme.Theme {
	t, _ := theme.Find(s.cookie(r, themeCookie)) // it may be gone since it was chosen
	return t
}

// userTheme returns the theme that a user chose, or the browser's if they didn't.
func (s *Server) userTheme(r *http.Request, userID string) (theme.Theme, error) {
	name, err := s.db.Preference(r.Context(), userID, themePreference)
	if err != nil || name == "" {
		return s.browserTheme(r), err
	}
	t, _ := theme.Find(name) // it may be gone since it was chosen
	return t, nil
}

// currentTheme returns the theme of the user who's signed in, if any, or else the
// browser's.
func (s *Server) currentTheme(r *http.Request) (theme.Theme, error) {
	sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if errors.Is(err, db.ErrNotFound) {
		return s.browserTheme(r), nil
	}
	if err != nil {
		return s.browserTheme(r), err
	}
	return s.userTheme(r, sess.UserID)
}

// themeCSS responds with the colors of the current theme. All pages use it, so
// that they don't need to know the theme themselves.
func (s *Server) themeCSS(w http.ResponseWriter, r *http.Request) {
	t, err := s.currentTheme(r)
	if err != nil {
		s.config.Logger.WarnContext(r.Context(), "Using the browser's theme", slog.Any("error", err))
	}
	// It may have been chosen in another browser.
	if t.Name != s.browserTheme(r).Name {
		s.setCookie(w, themeCookie, t.Name, themeLifetime)
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, stylesheet(t))
}

// stylesheet returns the variables of style.css with the colors of a theme. The
// default theme has none, as it's what style.css looks like by itself.
func stylesheet(t theme.Theme) string {
	if t.Name == theme.Default().Name {
		return ""
	}
	var b strings.Builder
	b.WriteString(":root {\n")
	for _, v := range []struct {
		name        string
		light, dark color.Color
	}{
		{"ink", t.Light.Text, t.Dark.Text},
		{"muted", t.Light.Muted, t.Dark.Muted},
		{"surface", t.Light.Surface, t.Dark.Surface},
		{"surface-strong", t.Light.SurfaceStrong, t.Dark.SurfaceStrong},
		{"primary", t.Light.Primary, t.Dark.Primary},
		{"on-primary", t.Light.OnPrimary, t.Dark.OnPrimary},
		{"project", t.Light.ListProject, t.Dark.ListProject},
		{"context", t.Light.ListContext, t.Dark.ListContext},
		{"priority", t.Light.ListPriority, t.Dark.ListPriority},
		{"date", t.Light.Info, t.Dark.Info},
		{"destructive", t.Light.Destructive, t.Dark.Destructive},
		{"on-destructive", t.Light.OnDestructive, t.Dark.OnDestructive},
	} {
		fmt.Fprintf(&b, "  --%s: light-dark(%s, %s);\n", v.name, hex(v.light), hex(v.dark))
	}
	b.WriteString("}\n")
	return b.String()
}

func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// markNames returns an item's details with its projects and contexts marked, for
// them to have colors.
func markNames(details string) template.HTML {
	words := strings.Split(details, " ")
	for i, word := range words {
		text := template.HTMLEscapeString(word)
		switch {
		case len(word) > 1 && word[0] == '+':
			text = `<span class="project">` + text + `</span>`
		case len(word) > 1 && word[0] == '@':
			text = `<span class="context">` + text + `</span>`
		}
		words[i] = text
	}
	return template.HTML(strings.Join(words, " "))
}

func (s *Server) chooseTheme(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	t, err := theme.Find(r.PostFormValue("theme"))
	if err != nil {
		return badRequest("%v", err)
	}
	if err := s.db.SetPreference(r.Context(), sess.UserID, themePreference, t.Name); err != nil {
		return err
	}
	s.setCookie(w, themeCookie, t.Name, themeLifetime)
	http.Redirect(w, r, "/settings#theme", http.StatusSeeOther)
	return nil
}
