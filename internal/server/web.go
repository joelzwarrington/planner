package server

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
)

//go:embed web
var webFiles embed.FS

// pages has a template for each page, which all have the layout.
var pages = func() map[string]*template.Template {
	layout := template.Must(template.New("layout.html").Funcs(template.FuncMap{
		"date": func(s string) string {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return s
			}
			return t.Format("2 Jan 2006")
		},
		"names": markNames,
	}).ParseFS(webFiles, "web/layout.html", "web/space.html", "web/personal.html", "web/keys.html"))
	pages := map[string]*template.Template{
		// The dashboard fills the screen, without the layout.
		"dashboard": template.Must(template.New("dashboard.html").Funcs(template.FuncMap{"names": markNames}).ParseFS(webFiles, "web/dashboard.html")),
	}
	for _, name := range []string{"home", "login", "register", "recover", "device", "settings", "codes", "message", "notfound", "spaces", "list", "calendar", "spacesettings", "join"} {
		pages[name] = template.Must(template.Must(layout.Clone()).ParseFS(webFiles, "web/"+name+".html"))
	}
	return pages
}()

const (
	sessionCookie  = "plannerd"
	ceremonyCookie = "plannerd-passkey"
	noticeCookie   = "plannerd-notice"
)

// notice is shown for a moment on the page that a form goes to.
type notice struct{ Title, Text string }

// notices are by the value of the cookie, so that it can't have any other text.
var notices = map[string]*notice{
	"authorized": {"Computer authorized", "You can go back to your terminal."},
	"canceled":   {"Login canceled", "The computer can't access your account."},
}

// takeNotice returns the notice to show, if any, and removes it.
func (s *Server) takeNotice(w http.ResponseWriter, r *http.Request) *notice {
	name := s.cookie(r, noticeCookie)
	if name == "" {
		return nil
	}
	s.setCookie(w, noticeCookie, "", 0)
	return notices[name]
}

var errUnverified = &statusError{status: http.StatusForbidden, message: "use your passkey first, then try again"}

func (s *Server) handleWeb() {
	page := func(pattern string, h handler) { s.handleWith(pattern, secure(h), writeErrorPage) }

	static, err := fs.Sub(webFiles, "web/static")
	if err != nil {
		panic(err) // the files are embedded
	}
	files := secureHeaders(http.StripPrefix("/static/", http.FileServerFS(static)))
	s.mux.Handle("GET /static/", files)
	s.mux.HandleFunc("GET /static/fonts/", func(w http.ResponseWriter, r *http.Request) {
		// Otherwise the text would change fonts each time a page loads.
		w.Header().Set("Cache-Control", "public, max-age=2592000")
		files.ServeHTTP(w, r)
	})

	s.mux.Handle("GET /theme.css", secureHeaders(http.HandlerFunc(s.themeCSS)))

	page("/", s.notFoundPage)
	page("GET /{$}", s.homePage)
	s.mux.Handle("GET /install.sh", secureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		http.ServeFileFS(w, r, webFiles, "web/install.sh")
	})))
	// It starts at the page to sign in, which goes to the user's space if they are.
	s.mux.Handle("GET /manifest.webmanifest", secureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		http.ServeFileFS(w, r, webFiles, "web/manifest.webmanifest")
	})))
	page("GET /spaces", s.signedIn(s.spacesPage))
	page("POST /spaces", s.signedIn(s.addSpace))
	page("GET /spaces/{space}", s.inSpace(s.listPage))
	page("POST /spaces/{space}", s.inSpace(s.addItem))
	page("GET /spaces/{space}/calendar", s.inSpace(s.calendarPage))
	page("GET /spaces/{space}/dashboard", s.inSpace(s.dashboardPage))
	for _, kind := range []string{planner.KindTasks, planner.KindEvents} {
		page("GET /spaces/{space}/"+kind, s.inSpace(s.oldListPage))
		page("GET /spaces/{space}/"+kind+"/{id}", s.inSpace(s.editPage(kind)))
		page("POST /spaces/{space}/"+kind+"/{id}", s.inSpace(s.editItem(kind)))
		page("POST /spaces/{space}/"+kind+"/{id}/delete", s.inSpace(s.deleteFromPage(kind)))
	}
	page("POST /spaces/{space}/tasks/{id}/done", s.inSpace(s.setTaskDone))
	page("GET /spaces/{space}/settings", s.inSpace(s.spaceSettingsPage))
	page("POST /spaces/{space}/members/remove", s.signedIn(s.ownSpace(s.removeMember)))
	page("POST /spaces/{space}/leave", s.inSpace(s.leave))
	page("POST /spaces/{space}/invites", s.signedIn(verified(s.ownSpace(s.addInvite))))
	page("POST /spaces/{space}/invites/remove", s.signedIn(s.ownSpace(s.removeInvite)))
	page("GET /join", s.limit(s.limiter, s.signedIn(s.joinPage)))
	page("POST /join", s.limit(s.limiter, s.signedIn(s.join)))
	page("GET /login", s.signInPage("login", "Sign in"))
	page("GET /register", s.signInPage("register", "Create an account"))
	page("GET /recover", s.recoverPage)
	page("POST /recover", s.limit(s.limiter, s.useRecoveryCode))
	page("GET /device", s.limit(s.limiter, s.signedIn(s.devicePage)))
	page("POST /device", s.limit(s.limiter, s.signedIn(s.approve)))
	page("GET /settings", s.signedIn(s.settingsPage))
	page("POST /settings/passkeys/remove", s.signedIn(verified(s.removePasskey)))
	page("POST /settings/computers/remove", s.signedIn(s.removeComputer))
	page("POST /settings/preferences", s.signedIn(s.setPreferences))
	page("POST /settings/recovery-codes", s.signedIn(verified(s.newRecoveryCodes)))
	page("POST /signout", s.signOut)

	// The scripts use these.
	s.handle("POST /spaces/{space}/line", s.inSpace(s.helpWithLine))
	s.handle("POST /register/begin", s.limit(s.limiter, s.beginRegister))
	s.handle("POST /register/finish", s.limit(s.limiter, s.finishRegister))
	s.handle("POST /login/begin", s.limit(s.limiter, s.beginLogin))
	s.handle("POST /login/finish", s.limit(s.limiter, s.finishLogin))
	s.handle("POST /verify/begin", s.limit(s.limiter, s.signedIn(s.beginVerify)))
	s.handle("POST /verify/finish", s.limit(s.limiter, s.signedIn(s.finishVerify)))
	s.handle("POST /passkeys/begin", s.limit(s.limiter, s.anySession(s.beginAddPasskey)))
	s.handle("POST /passkeys/finish", s.limit(s.limiter, s.anySession(s.finishAddPasskey)))
}

func secureHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'self'; manifest-src 'self'; "+
			"form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}

func secure(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) (err error) {
		secureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { err = h(w, r) })).ServeHTTP(w, r)
		return err
	}
}

// page is what the templates get.
type page struct {
	Title    string
	SignedIn bool
	Next     string // where to go after this page
	Error    string
	Notice   *notice    // that something was done, if any
	Menu     *spaceMenu // to switch between spaces, if any
	Data     any
}

// spaceMenu is in the header, instead of planner's name.
type spaceMenu struct {
	Current  api.Space // empty if the page isn't about a space
	Spaces   []api.Space
	View     string // that the links go to, or empty for the list
	Settings bool   // the page is the settings, of the current space if any
}

func render(w http.ResponseWriter, status int, name string, p page) error {
	var b bytes.Buffer
	if err := pages[name].Execute(&b, p); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(b.Bytes()) // fails if the client is gone
	return nil
}

func writeErrorPage(w http.ResponseWriter, status int, message string) {
	if err := render(w, status, "message", page{Title: "Something went wrong", Error: message}); err != nil {
		http.Error(w, message, status)
	}
}

// Browsers only accept a cookie with the __Host- prefix from the host itself, not
// from its subdomains. That needs HTTPS, which localhost doesn't have.
func (s *Server) cookieName(name string) (string, bool) {
	if strings.HasPrefix(s.config.URL, "https://") {
		return "__Host-" + name, true
	}
	return name, false
}

// setCookie sets a cookie, or removes it if there is no lifetime.
func (s *Server) setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	name, https := s.cookieName(name)
	maxAge := int(lifetime.Seconds())
	if maxAge == 0 {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: https, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) cookie(r *http.Request, name string) string {
	name, _ = s.cookieName(name)
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

type sessionHandler func(w http.ResponseWriter, r *http.Request, sess *db.Session) error

// anySession is for requests from a browser that's signed in, even if that was
// with a recovery code. Others go to the page to sign in.
func (s *Server) anySession(h sessionHandler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
		if errors.Is(err, db.ErrNotFound) {
			if r.Method == http.MethodGet {
				redirect(w, r, "/login", r.URL.RequestURI())
				return nil
			}
			return &statusError{status: http.StatusUnauthorized, message: "you're signed out, reload the page to sign in"}
		}
		if err != nil {
			return err
		}
		setUser(w, r, sess.UserID)
		return h(w, r, sess)
	}
}

// signedIn is for requests from a browser that's signed in with a passkey.
func (s *Server) signedIn(h sessionHandler) handler {
	return s.anySession(func(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
		if sess.Restricted() {
			if r.Method == http.MethodGet {
				redirect(w, r, "/recover", r.URL.RequestURI())
				return nil
			}
			return &statusError{status: http.StatusForbidden, message: "add a passkey first"}
		}
		return h(w, r, sess)
	})
}

// verified is for requests that need a passkey to have been used recently.
func verified(h sessionHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
		if !sess.Verified() {
			return errUnverified
		}
		return h(w, r, sess)
	}
}

// redirect goes to a page that goes to the next one when it's done.
func redirect(w http.ResponseWriter, r *http.Request, path, next string) {
	http.Redirect(w, r, path+"?"+url.Values{"next": {safeNext(next)}}.Encode(), http.StatusSeeOther)
}

const (
	spacesPath   = "/spaces"
	settingsPath = "/settings"
)

// safeNext returns where to go next, which is the list of spaces unless it's
// another known page. It never returns the address of another site.
func safeNext(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return spacesPath
	}
	switch {
	case u.Path == "/device":
		if code := db.NormalizeCode(u.Query().Get("code")); code != "" {
			return "/device?" + url.Values{"code": {code}}.Encode()
		}
		return "/device"
	case u.Path == "/join":
		return "/join?" + url.Values{"code": {u.Query().Get("code")}}.Encode()
	case u.Path == settingsPath, strings.HasPrefix(u.Path, "/spaces/") && path.Clean(u.Path) == u.Path:
		next := u.EscapedPath() // as IDs can have slashes
		if date := u.Query().Get("replaces"); date != "" {
			next += "?" + url.Values{"replaces": {date}}.Encode()
		}
		return next
	}
	return spacesPath
}

// nextPage is like safeNext for a user who's signed in. People with a single space
// go to it, rather than to a list of one.
func (s *Server) nextPage(ctx context.Context, userID, next string) (string, error) {
	next = safeNext(next)
	if next != spacesPath {
		return next, nil
	}
	spaces, err := s.db.Spaces(ctx, userID)
	if err != nil {
		return "", err
	}
	if len(spaces) == 1 {
		next += "/" + spaces[0].ID
	}
	return next, nil
}

// skipSignIn goes to the next page if the browser is already signed in, for pages
// that are only for signing in. It reports whether it did.
func (s *Server) skipSignIn(w http.ResponseWriter, r *http.Request) (bool, error) {
	sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if errors.Is(err, db.ErrNotFound) || err == nil && sess.Restricted() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	next, err := s.nextPage(r.Context(), sess.UserID, r.FormValue("next"))
	if err != nil {
		return false, err
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return true, nil
}

// homePage introduces planner to people who aren't signed in.
func (s *Server) homePage(w http.ResponseWriter, r *http.Request) error {
	_, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if err == nil {
		http.Redirect(w, r, "/spaces", http.StatusSeeOther)
		return nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return err
	}
	return render(w, http.StatusOK, "home", page{Title: "Plain text tasks and events", Data: s.config.URL})
}

// notFoundPage is for addresses that don't have a page.
func (s *Server) notFoundPage(w http.ResponseWriter, r *http.Request) error {
	if err := s.unknown(w, r); !errors.Is(err, db.ErrNotFound) {
		return err
	}
	sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	if err == nil {
		setUser(w, r, sess.UserID)
	}
	return render(w, http.StatusNotFound, "notfound", page{Title: "Page not found", SignedIn: err == nil})
}

// signInPage returns the page to sign in or to sign up, which go to the next
// page instead if the browser is already signed in.
func (s *Server) signInPage(name, title string) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if skipped, err := s.skipSignIn(w, r); skipped || err != nil {
			return err
		}
		next := safeNext(r.FormValue("next"))
		invited, err := s.invitedTo(r.Context(), next)
		if err != nil {
			return err
		}
		return render(w, http.StatusOK, name, page{
			Title: title,
			Next:  next,
			Data: struct {
				NeedsCode bool
				Invited   *api.Space // that they came to join, if any
			}{s.config.SignupCode != "", invited},
		})
	}
}

// invitedTo returns the space that the next page is an invite to, or nil if it isn't
// one that works.
func (s *Server) invitedTo(ctx context.Context, next string) (*api.Space, error) {
	u, err := url.Parse(next)
	if err != nil || u.Path != "/join" {
		return nil, nil
	}
	i, err := s.db.Invitation(ctx, u.Query().Get("code"), "")
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &i.Space, nil
}

// recoverPage asks for a recovery code, and then for a new passkey. After that, or
// if the browser was already signed in, it goes to the next page.
func (s *Server) recoverPage(w http.ResponseWriter, r *http.Request) error {
	if skipped, err := s.skipSignIn(w, r); skipped || err != nil {
		return err
	}
	return s.renderRecover(w, r, http.StatusOK, "")
}

func (s *Server) renderRecover(w http.ResponseWriter, r *http.Request, status int, message string) error {
	next := safeNext(r.FormValue("next"))
	sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	return render(w, status, "recover", page{
		Title: "Recover your account",
		Next:  next,
		Error: message,
		Data:  struct{ AddPasskey bool }{err == nil && sess.Restricted()},
	})
}

func (s *Server) useRecoveryCode(w http.ResponseWriter, r *http.Request) error {
	// Don't use up a code, or replace the session, if it isn't needed.
	if skipped, err := s.skipSignIn(w, r); skipped || err != nil {
		return err
	}
	token, userID, err := s.db.Recover(r.Context(), r.PostFormValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		return s.renderRecover(w, r, http.StatusUnauthorized, "That code is wrong or was already used.")
	}
	if err != nil {
		return err
	}
	setUser(w, r, userID)
	s.countLogin(r.Context(), "recovery")
	s.setCookie(w, sessionCookie, token, db.RecoveryLifetime)
	redirect(w, r, "/recover", r.PostFormValue("next"))
	return nil
}

// devicePage shows a computer that waits to be approved, or asks for its code.
func (s *Server) devicePage(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	return s.renderDevice(w, r, sess, http.StatusOK, r.FormValue("code"))
}

// maxShownSpaces is how many spaces the page to authorize a computer names.
const maxShownSpaces = 5

func (s *Server) renderDevice(w http.ResponseWriter, r *http.Request, sess *db.Session, status int, code string) error {
	p := page{Title: "Authorize a computer", SignedIn: true}
	if code != "" {
		login, err := s.db.Login(r.Context(), code)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if err == nil {
			u, err := s.db.User(r.Context(), sess.UserID)
			if err != nil {
				return err
			}
			spaces, err := s.db.Spaces(r.Context(), sess.UserID)
			if err != nil {
				return err
			}
			shown := spaces[:min(len(spaces), maxShownSpaces)]
			p.Next = api.DeviceURL("", login.Code)
			p.Data = struct {
				db.PendingLogin
				Account    string
				Spaces     []api.Space
				MoreSpaces int
				UnusedDays int // until the computer has to log in again
			}{login, u.Name, shown, len(spaces) - len(shown), int(db.TokenLifetime.Hours() / 24)}
		} else {
			status = http.StatusNotFound
			p.Error = "That code is wrong or expired."
		}
	}
	return render(w, status, "device", p)
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	approve := r.PostFormValue("decision") == "approve"
	if approve && !sess.Verified() {
		return errUnverified
	}
	code := r.PostFormValue("code")
	err := s.db.DecideLogin(r.Context(), code, sess.UserID, approve)
	if errors.Is(err, db.ErrNotFound) {
		return s.renderDevice(w, r, sess, http.StatusNotFound, code)
	}
	if err != nil {
		return err
	}
	next, err := s.nextPage(r.Context(), sess.UserID, "")
	if err != nil {
		return err
	}
	name := "authorized"
	if !approve {
		name = "canceled"
	}
	s.setCookie(w, noticeCookie, name, time.Minute)
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

// personalSettings are those of a user, on their own page and on those of spaces.
type personalSettings struct {
	Next          string // the page that they're on, to come back to
	Account       string
	Passkeys      []passkeyRow
	Computers     []db.Computer
	RecoveryCodes int
	Preferences   []preferenceRow
}

type passkeyRow struct{ ID, Name, CreatedAt, UsedAt string }

func (s *Server) personalSettings(r *http.Request, userID, next string) (personalSettings, error) {
	p := personalSettings{Next: next}
	u, err := s.db.User(r.Context(), userID)
	if err != nil {
		return p, err
	}
	p.Account = u.Name
	for _, k := range u.Passkeys {
		p.Passkeys = append(p.Passkeys, passkeyRow{encodeID(k.Credential.ID), k.Name, k.CreatedAt, k.UsedAt})
	}
	if p.Computers, err = s.db.Computers(r.Context(), userID); err != nil {
		return p, err
	}
	if p.RecoveryCodes, err = s.db.CountRecoveryCodes(r.Context(), userID); err != nil {
		return p, err
	}
	p.Preferences, err = s.preferenceRows(r, userID)
	return p, err
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	personal, err := s.personalSettings(r, sess.UserID, settingsPath)
	if err != nil {
		return err
	}
	spaces, err := s.db.Spaces(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "settings", page{
		Title:    "Personal settings",
		SignedIn: true,
		Menu:     &spaceMenu{Spaces: spaces, Settings: true},
		Data:     personal,
	})
}

// backToSettings goes to a section of the page that a personal setting was changed
// on, which can be that of a space.
func backToSettings(w http.ResponseWriter, r *http.Request, section string) {
	next := settingsPath
	if value := r.PostFormValue("next"); value != "" {
		next = safeNext(value)
	}
	http.Redirect(w, r, next+"#"+section, http.StatusSeeOther)
}

func encodeID(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	id, err := base64.RawURLEncoding.DecodeString(r.PostFormValue("id"))
	if err != nil {
		return db.ErrNotFound
	}
	if err := s.db.RemovePasskey(r.Context(), sess, id); err != nil {
		return err
	}
	backToSettings(w, r, "passkeys")
	return nil
}

func (s *Server) removeComputer(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	if err := s.db.RemoveComputer(r.Context(), sess.UserID, r.PostFormValue("id")); err != nil {
		return err
	}
	backToSettings(w, r, "computers")
	return nil
}

func (s *Server) newRecoveryCodes(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	next, err := s.nextPage(r.Context(), sess.UserID, r.PostFormValue("next"))
	if err != nil {
		return err
	}
	codes, err := s.db.NewRecoveryCodes(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "codes", page{
		Title:    "Save your recovery codes",
		SignedIn: true,
		Next:     next,
		Data:     codes,
	})
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) error {
	sess, err := s.db.Session(r.Context(), s.cookie(r, sessionCookie))
	if err == nil {
		err = s.db.SignOut(r.Context(), sess)
	}
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	s.setCookie(w, sessionCookie, "", 0)
	if next := r.PostFormValue("next"); next != "" {
		redirect(w, r, "/login", next) // to continue with another account
		return nil
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
	return nil
}
