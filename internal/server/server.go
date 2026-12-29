// Package server implements plannerd, which syncs tasks and events between
// computers, and between the members of a space.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

const (
	maxBody   = 512 << 10
	maxText   = 64 << 10 // of an item
	maxID     = 512
	maxName   = 100 // of a space, account or computer
	maxItems  = 20_000
	maxSpaces = 50
)

// Config is how to run a [Server].
type Config struct {
	Database string // file name
	// URL is the address that users connect to, from [api.ParseURL].
	URL string
	// PasskeyDomain is what passkeys belong to, either the host of the URL or a
	// domain that it's in. It's the host if empty. Existing passkeys stop working if
	// it changes.
	PasskeyDomain  string
	SignupCode     string // needed to create an account, if not empty
	MaxUsers       int
	ClientIPHeader string // set by a proxy in front of the server, if any
	Logger         *slog.Logger
}

// Server is the plannerd service.
type Server struct {
	config     Config
	store      *store
	limiter    *limiter // for requests that could be used to guess something
	polls      *limiter
	mux        *http.ServeMux
	handler    http.Handler // the mux, protected from other sites
	webauthn   *webauthn.WebAuthn
	ceremonies ceremonies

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
		limiter:    newLimiter(config.ClientIPHeader, 3*time.Second, limitBurst),
		polls:      newLimiter(config.ClientIPHeader, time.Second, limitBurst),
		mux:        http.NewServeMux(),
		ceremonies: ceremonies{byID: make(map[string]ceremony)},
	}
	protection := http.NewCrossOriginProtection()
	// The proxy may not pass on the host, which this is compared with otherwise.
	if err := protection.AddTrustedOrigin(config.URL); err != nil {
		return nil, err
	}
	s.handler = protection.Handler(s.mux)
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
	if s.webauthn, err = newWebAuthn(config.URL, config.PasskeyDomain); err != nil {
		return nil, err
	}
	if s.store, err = openStore(ctx, config.Database); err != nil {
		return nil, err
	}

	s.mux.HandleFunc("GET /healthz", s.health)
	s.handleWeb()
	s.handle("POST /api/logins", s.limit(s.limiter, s.startLogin))
	s.handle("POST /api/logins/poll", s.limit(s.polls, s.pollLogin))
	s.handle("DELETE /api/token", s.user(s.deleteToken))
	s.handle("GET /api/spaces", s.user(s.listSpaces))
	s.handle("POST /api/spaces", s.user(s.createSpace))
	s.handle("PATCH /api/spaces/{space}", s.user(s.owned(s.renameSpace)))
	s.handle("POST /api/spaces/{space}/invites", s.user(s.owned(s.createInvite)))
	s.handle("POST /api/join", s.limit(s.limiter, s.user(s.joinSpace)))
	for _, kind := range []string{planner.KindTasks, planner.KindEvents} {
		path := "/api/spaces/{space}/" + kind
		s.handle("GET "+path, s.member(s.listItems(kind)))
		s.handle("GET "+path+"/{id}", s.member(s.getItem(kind)))
		s.handle("PUT "+path+"/{id}", s.member(s.putItem(kind)))
		s.handle("DELETE "+path+"/{id}", s.member(s.deleteItem(kind)))
	}
	s.handle("/api/", s.unknown)
	return s, nil
}

// Close closes the database.
func (s *Server) Close() error { return s.store.db.Close() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// handler handles a request. An error that isn't a *statusError or one of the
// store's is logged, and hidden from the client.
type handler func(w http.ResponseWriter, r *http.Request) error

// statusError is an error to respond with.
type statusError struct {
	status  int
	message string
	reason  string // logged, if not empty
}

func (e *statusError) Error() string { return e.message }

func badRequest(format string, args ...any) error {
	return &statusError{status: http.StatusBadRequest, message: fmt.Sprintf(format, args...)}
}

// recorder keeps the status of a response, and what to log about the request.
type recorder struct {
	http.ResponseWriter
	status int
	user   string
	path   string // the route, or the real path if none matched
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// handle registers a handler that responds with JSON, with telemetry.
func (s *Server) handle(pattern string, h handler) {
	s.handleWith(pattern, h, func(w http.ResponseWriter, status int, message string) {
		writeJSON(w, status, api.Error{Error: message})
	})
}

// requestMessage is logged once for each request, with everything about it. It's
// meant to be easy to search for.
const requestMessage = "CANONICAL-REQUEST-LINE"

type queryKey struct{}

// handleWith registers a handler, with telemetry and a function that responds with
// errors.
func (s *Server) handleWith(pattern string, h handler, writeError func(w http.ResponseWriter, status int, message string)) {
	name := strings.TrimSuffix(pattern, "{$}") // which only means something to the mux
	route := name[strings.Index(name, "/"):]   // like in traces, without the method
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		r.URL.RawQuery, _ = r.Context().Value(queryKey{}).(string)
		// The real path can have anything in it, so log the route if there is one.
		rec := &recorder{ResponseWriter: w, status: http.StatusOK, path: route}
		r.Body = http.MaxBytesReader(rec, r.Body, maxBody)
		err := h(rec, r)
		level, attrs := slog.LevelInfo, []slog.Attr{slog.String("method", r.Method), slog.String("path", rec.path)}
		if err != nil {
			status, message := describe(err)
			if status == http.StatusInternalServerError {
				level = slog.LevelError
				attrs = append(attrs, slog.Any("error", err))
			}
			if e, ok := errors.AsType[*statusError](err); ok && e.reason != "" {
				attrs = append(attrs, slog.String("reason", e.reason))
			}
			writeError(rec, status, message)
		}
		attrs = append(attrs, slog.Int("status", rec.status), slog.Duration("duration", time.Since(start)))
		if rec.user != "" {
			attrs = append(attrs, slog.String("user", rec.user))
		}
		if space := r.PathValue("space"); space != "" && rec.status < 400 {
			attrs = append(attrs, slog.String("space", space))
		}
		s.config.Logger.LogAttrs(r.Context(), level, requestMessage, attrs...)
	})
	host := s.config.URL
	if u, err := url.Parse(host); err == nil {
		host = u.Host
	}
	traced := otelhttp.NewHandler(logged, name,
		otelhttp.WithServerName(host),
		otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true }),
		otelhttp.WithSpanNameFormatter(func(string, *http.Request) string { return name }),
	)
	// Queries can have login codes, so keep them out of traces.
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(context.WithValue(r.Context(), queryKey{}, r.URL.RawQuery))
		r.URL.RawQuery = ""
		r.Pattern = name // for the route in traces and metrics
		traced.ServeHTTP(w, r)
	})
}

// unknown is for requests that no other route matches. The mux only responds to a
// wrong method itself if there's no route like this one.
func (s *Server) unknown(w http.ResponseWriter, r *http.Request) error {
	if rec, ok := w.(*recorder); ok {
		rec.path = r.URL.EscapedPath() // on one line
	}
	var allowed []string
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		_, pattern := s.mux.Handler(&http.Request{Method: method, Host: r.Host, URL: r.URL})
		if strings.HasPrefix(pattern, method+" ") {
			allowed = append(allowed, method)
		}
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		return &statusError{status: http.StatusMethodNotAllowed, message: "the method isn't allowed"}
	}
	return errNotFound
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
	case errors.Is(err, errLastPasskey):
		return http.StatusConflict, err.Error()
	case errors.Is(err, errDenied), errors.Is(err, errFull), errors.Is(err, errTooMany):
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

// limit is for requests that don't need the client to be logged in, or that have
// a code that could be guessed.
func (s *Server) limit(l *limiter, h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !l.allow(r) {
			w.Header().Set("Retry-After", "60")
			return &statusError{status: http.StatusTooManyRequests, message: "too many requests, try again in a minute"}
		}
		return h(w, r)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	return strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
}

type userHandler func(w http.ResponseWriter, r *http.Request, userID string) error

// setUser adds the user that made a request to its telemetry.
func setUser(w http.ResponseWriter, r *http.Request, userID string) {
	if rec, ok := w.(*recorder); ok {
		rec.user = userID
	}
	trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("user.id", userID))
}

// user is for API requests that need a user.
func (s *Server) user(h userHandler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		unauthorized := &statusError{status: http.StatusUnauthorized, message: "not logged in"}
		token, ok := bearerToken(r)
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
		setUser(w, r, userID)
		return h(w, r, userID)
	}
}

type memberHandler func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error

// member is for API requests about a space.
func (s *Server) member(h memberHandler) handler { return s.user(s.joined(h)) }

// joined is for requests about a space from any of its members.
func (s *Server) joined(h memberHandler) userHandler { return s.withRole(h, roleOwner, roleMember) }

// owned is for requests about a space that only its owner can make.
func (s *Server) owned(h memberHandler) userHandler { return s.withRole(h, roleOwner) }

// withRole is for requests about a space from users with one of the roles in it. All
// of them go through here, which is what keeps users out of each other's spaces.
func (s *Server) withRole(h memberHandler, roles ...string) userHandler {
	return func(w http.ResponseWriter, r *http.Request, userID string) error {
		spaceID := r.PathValue("space")
		role, err := s.store.role(r.Context(), spaceID, userID)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, role) {
			return &statusError{status: http.StatusForbidden, message: "only the owner of the space can do that"}
		}
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("plannerd.space.id", spaceID))
		return h(w, r, userID, spaceID)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.db.PingContext(r.Context()); err != nil {
		s.config.Logger.ErrorContext(r.Context(), "health check failed", "error", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

// startLogin starts a login for a CLI, which a user has to approve on the website.
func (s *Server) startLogin(w http.ResponseWriter, r *http.Request) error {
	var req api.LoginRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	computer, err := checkName(req.Computer)
	if err != nil {
		return err
	}
	secret, code, err := s.store.startLogin(r.Context(), computer, s.limiter.address(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, api.PendingLogin{
		Secret:    secret,
		Code:      code,
		URL:       s.config.URL,
		ExpiresIn: int(loginLifetime.Seconds()),
	})
	return nil
}

func (s *Server) pollLogin(w http.ResponseWriter, r *http.Request) error {
	var req api.PollRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	token, userID, account, err := s.store.finishLogin(r.Context(), req.Secret)
	if errors.Is(err, errNotFound) {
		return &statusError{status: http.StatusNotFound, message: "the login expired, try again"}
	}
	if err != nil {
		return err
	}
	if token != "" {
		setUser(w, r, userID)
		s.countLogin(r.Context(), "computer")
	}
	writeJSON(w, http.StatusOK, api.Login{Token: token, Account: account})
	return nil
}

// deleteToken logs out the CLI that makes the request.
func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request, _ string) error {
	token, _ := bearerToken(r)
	if err := s.store.removeToken(r.Context(), token); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) countLogin(ctx context.Context, method string) {
	s.logins.Add(ctx, 1, metric.WithAttributes(attribute.String("method", method)))
}

// checkName returns a name without spaces around it.
func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", badRequest("the name must have 1 to %d characters", maxName)
	}
	return name, nil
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
	return checkName(req.Name)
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
		return "", &statusError{status: http.StatusPreconditionRequired, message: `use If-Match with the item's revision, or "If-None-Match: *" to create it`}
	}
	return tag, nil
}

// checkItem returns an error if an item can't be stored.
func checkItem(kind, id, text string) error {
	if len(id) > maxID || len(text) > maxText {
		return &statusError{status: http.StatusRequestEntityTooLarge, message: fmt.Sprintf("items can't be larger than %d KiB", maxText>>10)}
	}
	if err := planner.CheckItem(kind, id, text); err != nil {
		return badRequest("%v", err)
	}
	return nil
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
		if err := checkItem(kind, id, req.Text); err != nil {
			return err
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
