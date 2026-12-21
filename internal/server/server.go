// Package server implements plannerd, which syncs tasks and events between the
// user's computers.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/crypto/ssh"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/sshsig"
	"joelw.dev/planner/syncer"
)

const (
	challengeLifetime = 5 * time.Minute // long enough to type a passphrase
	maxChallenges     = 10_000

	maxBody   = 512 << 10
	maxText   = 64 << 10 // of an item
	maxID     = 512
	maxName   = 100 // of a space
	maxItems  = 20_000
	maxSpaces = 50
	maxKeys   = 50
)

// Config is how to run a [Server].
type Config struct {
	Database string // file name
	// URL is the address that clients use, from [api.ParseURL]. Clients can't log
	// in with another one.
	URL            string
	SignupCode     string // needed to create an account, if not empty
	MaxUsers       int
	ClientIPHeader string // set by a proxy in front of the server, if any
	Logger         *slog.Logger
}

// Server is the plannerd service.
type Server struct {
	config  Config
	store   *store
	limiter limiter
	mux     *http.ServeMux

	mu         sync.Mutex
	challenges map[string]time.Time // when they expire

	logins    metric.Int64Counter
	signups   metric.Int64Counter
	written   metric.Int64Counter
	conflicts metric.Int64Counter
}

// New opens the database, creating it if needed. SetupTelemetry must be called
// first, if at all.
func New(ctx context.Context, config Config) (*Server, error) {
	s := &Server{
		config:     config,
		limiter:    limiter{header: config.ClientIPHeader, clients: make(map[string]*limited)},
		mux:        http.NewServeMux(),
		challenges: make(map[string]time.Time),
	}
	meter := otel.Meter(scope)
	for _, c := range []struct {
		counter           *metric.Int64Counter
		name, description string
	}{
		{&s.logins, "plannerd.logins", "Successful logins"},
		{&s.signups, "plannerd.signups", "Accounts created"},
		{&s.written, "plannerd.items.written", "Items created, updated or deleted"},
		{&s.conflicts, "plannerd.items.conflicts", "Writes rejected because the item had changed"},
	} {
		var err error
		if *c.counter, err = meter.Int64Counter(c.name, metric.WithDescription(c.description)); err != nil {
			return nil, err
		}
	}
	var err error
	if s.store, err = openStore(ctx, config.Database); err != nil {
		return nil, err
	}

	s.mux.HandleFunc("GET /healthz", s.health)
	s.handle("POST /api/challenge", s.limit(s.createChallenge))
	s.handle("POST /api/login", s.limit(s.login))
	s.handle("GET /api/keys", s.user(s.listKeys))
	s.handle("POST /api/keys", s.user(s.addKey))
	s.handle("GET /api/spaces", s.user(s.listSpaces))
	s.handle("POST /api/spaces", s.user(s.createSpace))
	s.handle("PATCH /api/spaces/{space}", s.member(s.renameSpace))
	for _, kind := range []string{planner.KindTasks, planner.KindEvents} {
		path := "/api/spaces/{space}/" + kind
		s.handle("GET "+path, s.member(s.listItems(kind)))
		s.handle("GET "+path+"/{id}", s.member(s.getItem(kind)))
		s.handle("PUT "+path+"/{id}", s.member(s.putItem(kind)))
		s.handle("DELETE "+path+"/{id}", s.member(s.deleteItem(kind)))
	}
	return s, nil
}

// Close closes the database.
func (s *Server) Close() error { return s.store.db.Close() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// handler handles a request. An error that isn't a *statusError or one of the
// store's is logged, and hidden from the client.
type handler func(w http.ResponseWriter, r *http.Request) error

// statusError is an error to respond with.
type statusError struct {
	status  int
	message string
}

func (e *statusError) Error() string { return e.message }

func badRequest(format string, args ...any) error {
	return &statusError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

// recorder keeps the status of a response, and the user that made the request.
type recorder struct {
	http.ResponseWriter
	status int
	user   string
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// handle registers a handler, with telemetry.
func (s *Server) handle(pattern string, h handler) {
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		r.Body = http.MaxBytesReader(rec, r.Body, maxBody)
		level, attrs := slog.LevelInfo, []slog.Attr{slog.String("route", pattern)}
		if err := h(rec, r); err != nil {
			status, message := describe(err)
			if status == http.StatusInternalServerError {
				level = slog.LevelError
				attrs = append(attrs, slog.Any("error", err))
			}
			writeJSON(rec, status, api.Error{Error: message})
		}
		attrs = append(attrs, slog.Int("status", rec.status), slog.Duration("duration", time.Since(start)))
		if rec.user != "" {
			attrs = append(attrs, slog.String("user", rec.user))
		}
		if space := r.PathValue("space"); space != "" && rec.status < 400 {
			attrs = append(attrs, slog.String("space", space))
		}
		s.config.Logger.LogAttrs(r.Context(), level, "request", attrs...)
	})
	host := s.config.URL
	if u, err := url.Parse(host); err == nil {
		host = u.Host
	}
	s.mux.Handle(pattern, otelhttp.NewHandler(logged, pattern,
		otelhttp.WithServerName(host),
		otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true }),
		otelhttp.WithSpanNameFormatter(func(string, *http.Request) string { return pattern }),
	))
}

// describe returns how to respond to an error.
func describe(err error) (status int, message string) {
	if e, ok := errors.AsType[*statusError](err); ok {
		return e.status, e.message
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge, "the request is too large"
	}
	switch {
	case errors.Is(err, errNotFound):
		return http.StatusNotFound, err.Error()
	case errors.Is(err, errKeyInUse):
		return http.StatusConflict, err.Error()
	case errors.Is(err, errSignupCode), errors.Is(err, errFull), errors.Is(err, errTooMany):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, syncer.ErrConflict):
		return http.StatusPreconditionFailed, err.Error()
	case errors.Is(err, syncer.ErrUnknownCursor):
		return http.StatusGone, err.Error()
	case errors.Is(err, context.Canceled):
		return 499, "canceled" // by the client, which won't see this
	}
	return http.StatusInternalServerError, "internal error"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // fails if the client is gone
}

func readJSON(r *http.Request, v any) error {
	err := json.NewDecoder(r.Body).Decode(v)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	if err != nil {
		return badRequest("the request isn't valid JSON")
	}
	return nil
}

// limit is for requests that don't need the client to be logged in.
func (s *Server) limit(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !s.limiter.allow(r) {
			w.Header().Set("Retry-After", "60")
			return &statusError{http.StatusTooManyRequests, "too many requests, try again in a minute"}
		}
		return h(w, r)
	}
}

type userHandler func(w http.ResponseWriter, r *http.Request, userID string) error

// user is for requests that need a user.
func (s *Server) user(h userHandler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		unauthorized := &statusError{http.StatusUnauthorized, "not logged in"}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			return unauthorized
		}
		userID, err := s.store.authenticate(r.Context(), token)
		if errors.Is(err, errNotFound) {
			return unauthorized
		}
		if err != nil {
			return err
		}
		if rec, ok := w.(*recorder); ok {
			rec.user = userID
		}
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("user.id", userID))
		return h(w, r, userID)
	}
}

type memberHandler func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error

// member is for requests about a space. All of them go through here, which is
// what keeps users out of each other's spaces.
func (s *Server) member(h memberHandler) handler {
	return s.user(func(w http.ResponseWriter, r *http.Request, userID string) error {
		spaceID := r.PathValue("space")
		role, err := s.store.role(r.Context(), spaceID, userID)
		if err != nil {
			return err
		}
		// Other roles are for sharing, and will need to be checked by method.
		if role != roleOwner {
			return errNotFound
		}
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("plannerd.space.id", spaceID))
		return h(w, r, userID, spaceID)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.db.PingContext(r.Context()); err != nil {
		s.config.Logger.ErrorContext(r.Context(), "health check failed", "error", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

func (s *Server) createChallenge(w http.ResponseWriter, r *http.Request) error {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for c, expires := range s.challenges {
		if now.After(expires) {
			delete(s.challenges, c)
		}
	}
	if len(s.challenges) >= maxChallenges {
		return &statusError{http.StatusServiceUnavailable, "too many logins, try again later"}
	}
	c := rand.Text()
	s.challenges[c] = now.Add(challengeLifetime)
	writeJSON(w, http.StatusOK, api.Challenge{Challenge: c, URL: s.config.URL})
	return nil
}

// useChallenge reports whether a challenge is valid, which it's only once.
func (s *Server) useChallenge(c string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, exists := s.challenges[c]
	delete(s.challenges, c)
	return exists && time.Now().Before(expires)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var req api.LoginRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if !s.useChallenge(req.Challenge) {
		return &statusError{http.StatusUnauthorized, "the login expired, try again"}
	}
	message := api.Challenge{Challenge: req.Challenge, URL: s.config.URL}.Message()
	key, err := sshsig.Verify(message, []byte(req.Signature), api.SignatureNamespace)
	if err != nil {
		return &statusError{http.StatusUnauthorized, err.Error()}
	}
	login, userID, err := s.store.login(r.Context(), newKey(key), func(users int) error {
		if subtle.ConstantTimeCompare([]byte(req.Code), []byte(s.config.SignupCode)) != 1 && s.config.SignupCode != "" {
			return errSignupCode
		}
		if users >= s.config.MaxUsers {
			return errFull
		}
		return nil
	})
	if err != nil {
		return err
	}
	if rec, ok := w.(*recorder); ok {
		rec.user = userID
	}
	s.logins.Add(r.Context(), 1)
	status := http.StatusOK
	if login.Created {
		status = http.StatusCreated
		s.signups.Add(r.Context(), 1)
	}
	writeJSON(w, status, login)
	return nil
}

func newKey(key ssh.PublicKey) api.Key {
	return api.Key{
		Fingerprint: ssh.FingerprintSHA256(key),
		PublicKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
		CreatedAt:   now(),
	}
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request, userID string) error {
	keys, err := s.store.keys(r.Context(), userID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, keys)
	return nil
}

func (s *Server) addKey(w http.ResponseWriter, r *http.Request, userID string) error {
	var req api.KeyRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(req.PublicKey))
	if err != nil {
		return badRequest("not an SSH public key")
	}
	if err := sshsig.CheckKey(parsed); err != nil {
		return badRequest("%v", err)
	}
	key := newKey(parsed)
	if err := s.store.addKey(r.Context(), userID, key, maxKeys); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, key)
	return nil
}

func (s *Server) listSpaces(w http.ResponseWriter, r *http.Request, userID string) error {
	spaces, err := s.store.spaces(r.Context(), userID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, spaces)
	return nil
}

// readName reads the name of a space.
func readName(r *http.Request) (string, error) {
	var req api.SpaceRequest
	if err := readJSON(r, &req); err != nil {
		return "", err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", badRequest("the name must have 1 to %d characters", maxName)
	}
	return name, nil
}

func (s *Server) createSpace(w http.ResponseWriter, r *http.Request, userID string) error {
	name, err := readName(r)
	if err != nil {
		return err
	}
	space, err := s.store.createSpace(r.Context(), userID, name, maxSpaces)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, space)
	return nil
}

func (s *Server) renameSpace(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	name, err := readName(r)
	if err != nil {
		return err
	}
	if err := s.store.renameSpace(r.Context(), spaceID, name); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, api.Space{ID: spaceID, Name: name})
	return nil
}

func (s *Server) listItems(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
		changes, err := s.store.changes(r.Context(), spaceID, kind, r.URL.Query().Get("cursor"))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, changes)
		return nil
	}
}

func (s *Server) getItem(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
		item, err := s.store.item(r.Context(), spaceID, kind, r.PathValue("id"))
		if err != nil {
			return err
		}
		w.Header().Set("ETag", api.ETag(item.Revision))
		writeJSON(w, http.StatusOK, item)
		return nil
	}
}

// revision returns the revision that a write is meant to replace, or an empty
// string to create an item.
func revision(r *http.Request) (string, error) {
	match, noneMatch := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
	if match == "" && noneMatch == "*" && r.Method == http.MethodPut {
		return "", nil
	}
	tag, isTag := strings.CutPrefix(match, `"`)
	tag, isTag2 := strings.CutSuffix(tag, `"`)
	if noneMatch != "" || !isTag || !isTag2 || tag == "" {
		return "", &statusError{http.StatusPreconditionRequired, `use If-Match with the item's revision, or "If-None-Match: *" to create it`}
	}
	return tag, nil
}

func (s *Server) putItem(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		rev, err := revision(r)
		if err != nil {
			return err
		}
		var req api.ItemRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		id := r.PathValue("id")
		if len(id) > maxID || len(req.Text) > maxText {
			return &statusError{http.StatusRequestEntityTooLarge, fmt.Sprintf("items can't be larger than %d KiB", maxText>>10)}
		}
		if err := planner.CheckItem(kind, id, req.Text); err != nil {
			return badRequest("%v", err)
		}
		op, status := syncer.Update, http.StatusOK
		if rev == "" {
			op, status = syncer.Create, http.StatusCreated
		}
		item, err := s.write(r.Context(), userID, spaceID, kind, id, rev, &req.Text, op)
		if err != nil {
			return err
		}
		w.Header().Set("ETag", api.ETag(item.Revision))
		writeJSON(w, status, item)
		return nil
	}
}

func (s *Server) deleteItem(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		rev, err := revision(r)
		if err != nil {
			return err
		}
		if _, err := s.write(r.Context(), userID, spaceID, kind, r.PathValue("id"), rev, nil, syncer.Delete); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Server) write(ctx context.Context, userID, spaceID, kind, id, rev string, text *string, op syncer.Op) (syncer.Item, error) {
	item, err := s.store.write(ctx, userID, spaceID, kind, id, rev, text, maxItems)
	attrs := metric.WithAttributes(attribute.String("kind", kind), attribute.String("op", string(op)))
	switch {
	case err == nil:
		s.written.Add(ctx, 1, attrs)
	case errors.Is(err, syncer.ErrConflict):
		s.conflicts.Add(ctx, 1, attrs)
	}
	return item, err
}
