package server

import (
	"fmt"
	"html/template"
	"image/color"
	"net/http"
	"strings"
	"time"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/theme"
)

const (
	themeCookie   = "plannerd-theme"
	themeLifetime = 365 * 24 * time.Hour
)

// theme returns the theme that was chosen in the browser, or the default one.
func (s *Server) theme(r *http.Request) theme.Theme {
	t, _ := theme.Find(s.cookie(r, themeCookie)) // it may be gone since it was chosen
	return t
}

// themeCSS responds with the colors of the browser's theme. All pages use it, so
// that they don't need to know the theme themselves.
func (s *Server) themeCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, stylesheet(s.theme(r)))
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

func (s *Server) chooseTheme(w http.ResponseWriter, r *http.Request, _ *db.Session) error {
	t, err := theme.Find(r.PostFormValue("theme"))
	if err != nil {
		return badRequest("%v", err)
	}
	s.setCookie(w, themeCookie, t.Name, themeLifetime)
	http.Redirect(w, r, "/settings#theme", http.StatusSeeOther)
	return nil
}
