package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
)

const (
	ceremonyLifetime = 5 * time.Minute
	maxCeremonies    = 10_000
)

func newWebAuthn(serverURL, domain string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	domain = strings.ToLower(domain)
	if domain == "" {
		domain = host
	}
	// Browsers refuse other domains, and those that anyone can register names in.
	if domain != host && (!strings.HasSuffix(host, "."+domain) || !strings.Contains(domain, ".")) {
		return nil, fmt.Errorf("invalid passkey domain %q, want %s or a domain that it's in", domain, host)
	}
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyLifetime, TimeoutUVD: ceremonyLifetime}
	return webauthn.New(&webauthn.Config{
		RPID:          domain,
		RPDisplayName: "planner",
		RPOrigins:     []string{serverURL},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
}

// ceremony is what has to be remembered while the browser asks for a passkey. It
// belongs to the browser with its ID in a cookie.
type ceremony struct {
	kind    string // the route that it's for
	data    webauthn.SessionData
	user    *db.User // nil when signing in, as they aren't known yet
	expires time.Time
}

type ceremonies struct {
	mu   sync.Mutex
	byID map[string]ceremony
}

func (c *ceremonies) add(cer ceremony) (id string, err error) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.byID) >= maxCeremonies {
		for id, old := range c.byID {
			if now.After(old.expires) {
				delete(c.byID, id)
			}
		}
		if len(c.byID) >= maxCeremonies {
			return "", &statusError{status: http.StatusServiceUnavailable, message: "too many people are signing in, try again later"}
		}
	}
	id = rand.Text()
	cer.expires = now.Add(ceremonyLifetime)
	c.byID[id] = cer
	return id, nil
}

// take returns a ceremony, which only works once.
func (c *ceremonies) take(id, kind string) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cer, ok := c.byID[id]
	delete(c.byID, id)
	return cer, ok && cer.kind == kind && time.Now().Before(cer.expires)
}

// begin responds with the options for the browser to ask for a passkey.
func (s *Server) begin(w http.ResponseWriter, kind string, u *db.User, data *webauthn.SessionData, options any) error {
	id, err := s.ceremonies.add(ceremony{kind: kind, data: *data, user: u})
	if err != nil {
		return err
	}
	s.setCookie(w, ceremonyCookie, id, ceremonyLifetime)
	writeJSON(w, http.StatusOK, options)
	return nil
}

// finish returns the ceremony that a browser started.
func (s *Server) finish(w http.ResponseWriter, r *http.Request, kind string) (ceremony, error) {
	c, ok := s.ceremonies.take(s.cookie(r, ceremonyCookie), kind)
	s.setCookie(w, ceremonyCookie, "", 0)
	if !ok {
		return ceremony{}, &statusError{status: http.StatusBadRequest, message: "that took too long, try again"}
	}
	return c, nil
}

// rejected hides why a passkey wasn't accepted from the browser, and has it
// logged. The error's other fields may have challenges.
func rejected(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	if e, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return e
	}
	reason := "unknown"
	if e, ok := errors.AsType[*protocol.Error](err); ok {
		reason = e.Details
	}
	return &statusError{status: http.StatusBadRequest, message: "the passkey wasn't accepted", reason: reason}
}

func (s *Server) beginRegistration(w http.ResponseWriter, kind string, u *db.User) error {
	options, data, err := s.webauthn.BeginRegistration(u, webauthn.WithExclusions(u.Descriptors()))
	if err != nil {
		return err
	}
	return s.begin(w, kind, u, data, options)
}

func (s *Server) finishRegistration(r *http.Request, c ceremony) (db.Passkey, error) {
	response, err := protocol.ParseCredentialCreationResponseBody(r.Body)
	if err != nil {
		return db.Passkey{}, rejected(err)
	}
	credential, err := s.webauthn.CreateCredential(c.user, c.data, response)
	if err != nil {
		return db.Passkey{}, rejected(err)
	}
	return db.Passkey{Name: browserName(r.UserAgent()), Credential: *credential}, nil
}

func (s *Server) beginRegister(w http.ResponseWriter, r *http.Request) error {
	var req struct{ Name, Code string }
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if s.config.SignupCode != "" && subtle.ConstantTimeCompare([]byte(req.Code), []byte(s.config.SignupCode)) != 1 {
		return &statusError{status: http.StatusForbidden, message: "the signup code is wrong"}
	}
	name, err := checkName(req.Name)
	if err != nil {
		return err
	}
	// This is checked again later, but by then there's a passkey that doesn't work.
	if err := s.db.CheckUsers(r.Context(), s.config.MaxUsers); err != nil {
		return err
	}
	return s.beginRegistration(w, "register", &db.User{ID: planner.NewID(), Name: name})
}

func (s *Server) finishRegister(w http.ResponseWriter, r *http.Request) error {
	c, err := s.finish(w, r, "register")
	if err != nil {
		return err
	}
	p, err := s.finishRegistration(r, c)
	if err != nil {
		return err
	}
	token, err := s.db.CreateUser(r.Context(), c.user, p, s.config.MaxUsers)
	if err != nil {
		return err
	}
	setUser(w, r, c.user.ID)
	s.signups.Add(r.Context(), 1)
	s.countLogin(r.Context(), "passkey")
	s.setCookie(w, sessionCookie, token, db.SessionLifetime)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) beginLogin(w http.ResponseWriter, r *http.Request) error {
	options, data, err := s.webauthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	return s.begin(w, "login", nil, data, options)
}

func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request) error {
	c, err := s.finish(w, r, "login")
	if err != nil {
		return err
	}
	response, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		return rejected(err)
	}
	var lookupErr error
	u, credential, err := s.webauthn.ValidatePasskeyLogin(func(_, userID []byte) (webauthn.User, error) {
		u, err := s.db.User(r.Context(), string(userID))
		if err != nil {
			lookupErr = err
			return nil, err
		}
		return u, nil
	}, c.data, response)
	if lookupErr != nil && !errors.Is(lookupErr, db.ErrNotFound) {
		return lookupErr
	}
	if err != nil {
		return rejected(err)
	}
	userID := string(u.WebAuthnID())
	token, err := s.db.SignIn(r.Context(), userID, credential)
	if err != nil {
		return err
	}
	setUser(w, r, userID)
	s.countLogin(r.Context(), "passkey")
	s.setCookie(w, sessionCookie, token, db.SessionLifetime)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// beginVerify asks a user who's signed in for a passkey, unless they used one
// recently.
func (s *Server) beginVerify(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	if sess.Verified() {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	u, err := s.db.User(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	options, data, err := s.webauthn.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	return s.begin(w, "verify", u, data, options)
}

func (s *Server) finishVerify(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	c, err := s.finish(w, r, "verify")
	if err != nil {
		return err
	}
	if c.user.ID != sess.UserID {
		return db.ErrNotFound
	}
	response, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		return rejected(err)
	}
	credential, err := s.webauthn.ValidateLogin(c.user, c.data, response)
	if err != nil {
		return rejected(err)
	}
	if err := s.db.Verify(r.Context(), sess, credential); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Adding a passkey is what a restricted session is for. Others need a passkey
// first.
func canAddPasskey(sess *db.Session) error {
	if sess.Restricted() || sess.Verified() {
		return nil
	}
	return errUnverified
}

func (s *Server) beginAddPasskey(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	if err := canAddPasskey(sess); err != nil {
		return err
	}
	u, err := s.db.User(r.Context(), sess.UserID)
	if err != nil {
		return err
	}
	return s.beginRegistration(w, "add", u)
}

// The session was checked when this began, and the ceremony doesn't last longer
// than a check does.
func (s *Server) finishAddPasskey(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	c, err := s.finish(w, r, "add")
	if err != nil {
		return err
	}
	if c.user.ID != sess.UserID {
		return db.ErrNotFound
	}
	p, err := s.finishRegistration(r, c)
	if err != nil {
		return err
	}
	token, err := s.db.AddPasskey(r.Context(), sess, p)
	if err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, token, db.SessionLifetime)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// browserName describes a browser, to tell passkeys apart.
func browserName(userAgent string) string {
	find := func(names [][2]string) string {
		for _, n := range names {
			if strings.Contains(userAgent, n[0]) {
				return n[1]
			}
		}
		return ""
	}
	// Browsers pretend to be others, so the order matters.
	browser := find([][2]string{
		{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
	})
	system := find([][2]string{
		{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Mac OS X", "Mac"},
		{"Windows", "Windows"}, {"CrOS", "Chromebook"}, {"Linux", "Linux"},
	})
	if browser == "" || system == "" {
		return "Unknown browser"
	}
	return browser + " on " + system
}
