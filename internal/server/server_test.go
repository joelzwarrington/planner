package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server/servertest"
	"joelw.dev/planner/internal/syncer"
)

const serverURL = "https://planner.example.com"

// testServer is a server with a connection to its database, to look at and change
// what's in it.
type testServer struct {
	*Server
	database *db.DB
	sql      *sql.DB
}

func start(t *testing.T, config Config) (*testServer, string) {
	t.Helper()
	return startWith(t, filepath.Join(t.TempDir(), "test #1.db"), config)
}

// startWith is like start, with the name of the database file.
func startWith(t *testing.T, name string, config Config) (*testServer, string) {
	t.Helper()
	config.URL = serverURL
	if config.MaxUsers == 0 {
		config.MaxUsers = 10
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	database, err := db.Open(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	conn, err := sql.Open("sqlite", "file:"+neturl.PathEscape(name)+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s, err := New(database, config)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	return &testServer{s, database, conn}, ts.URL
}

func newBrowser(t *testing.T, url string) *servertest.Browser {
	t.Helper()
	return servertest.NewBrowser(t, serverURL, url)
}

// login logs in a CLI, approved by a user who's signed in.
func login(t *testing.T, url string, b *servertest.Browser) string {
	t.Helper()
	client := api.NewClient(url, "")
	pending, err := client.StartLogin(t.Context(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Approve(t.Context(), pending.Code); err != nil {
		t.Fatal(err)
	}
	l, err := client.PollLogin(t.Context(), pending.Secret)
	if err != nil || l.Token == "" {
		t.Fatalf("got %+v, %v", l, err)
	}
	return l.Token
}

// signup returns a client for a new user, and the user's first space.
func signup(t *testing.T, url string) (*api.Client, api.Space, string) {
	t.Helper()
	b := newBrowser(t, url)
	if err := b.SignUp(t.Context(), "joel", ""); err != nil {
		t.Fatal(err)
	}
	token := login(t, url, b)
	client := api.NewClient(url, token)
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 1 || spaces[0].Name != "personal" {
		t.Fatalf("got spaces %v", spaces)
	}
	return client, spaces[0], token
}

func TestItems(t *testing.T) {
	s, url := start(t, Config{})
	ctx := t.Context()
	client, space, _ := signup(t, url)
	tasks := client.Provider(space.ID, planner.KindTasks)

	empty, err := tasks.Changes(ctx, "")
	if err != nil || empty.Cursor == "" {
		t.Fatalf("got %+v, %v", empty, err)
	}
	one, err := tasks.Put(ctx, syncer.Item{ID: "a", Text: "Buy milk id:a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Put(ctx, syncer.Item{ID: "a", Text: "Buy bread id:a"}); !errors.Is(err, syncer.ErrConflict) {
		t.Errorf("creating again: got error %v", err)
	}
	two, err := tasks.Put(ctx, syncer.Item{ID: "a", Revision: one.Revision, Text: "Buy bread id:a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Put(ctx, one); !errors.Is(err, syncer.ErrConflict) {
		t.Errorf("updating an old revision: got error %v", err)
	}
	if err := tasks.Delete(ctx, "a", one.Revision); !errors.Is(err, syncer.ErrConflict) {
		t.Errorf("deleting an old revision: got error %v", err)
	}

	changes, err := tasks.Changes(ctx, empty.Cursor)
	if err != nil || !slices.Equal(changes.Items, []syncer.Item{two}) {
		t.Errorf("got %+v, %v", changes, err)
	}
	if err := tasks.Delete(ctx, "a", two.Revision); err != nil {
		t.Fatal(err)
	}
	if changes, err = tasks.Changes(ctx, changes.Cursor); err != nil || len(changes.Items) != 0 || !slices.Equal(changes.Deleted, []string{"a"}) {
		t.Errorf("got %+v, %v", changes, err)
	}
	if all, err := tasks.Changes(ctx, ""); err != nil || len(all.Items) != 0 || all.Cursor != changes.Cursor {
		t.Errorf("got %+v, %v", all, err)
	}
	if _, err := tasks.Changes(ctx, "unknown"); !errors.Is(err, syncer.ErrUnknownCursor) {
		t.Errorf("got error %v", err)
	}
	if _, err := tasks.Put(ctx, syncer.Item{ID: "a", Text: "Again id:a"}); err != nil {
		t.Errorf("creating a deleted item: %v", err)
	}

	var versions int
	if err := s.sql.QueryRow("SELECT count(*) FROM history WHERE item_id = 'a'").Scan(&versions); err != nil || versions != 4 {
		t.Errorf("got %d versions, %v", versions, err)
	}
}

// Events that were imported have IDs that were made by other apps.
func TestItemIDs(t *testing.T) {
	_, url := start(t, Config{})
	client, space, _ := signup(t, url)
	events := client.Provider(space.ID, planner.KindEvents)
	for _, id := range []string{"abc@google.com", "https://example.com//a/../b?c=d#e", "50%", "%2F", "a+b", "é"} {
		text := "2026-12-25 Christmas id:" + id
		item, err := events.Put(t.Context(), syncer.Item{ID: id, Text: text})
		if err != nil || item.ID != id {
			t.Errorf("%q: got %+v, %v", id, item, err)
			continue
		}
		if err := events.Delete(t.Context(), id, item.Revision); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestInvalidItems(t *testing.T) {
	_, url := start(t, Config{})
	client, space, token := signup(t, url)
	for _, tt := range []struct{ kind, text string }{
		{planner.KindTasks, ""},
		{planner.KindTasks, "Buy milk"},
		{planner.KindTasks, "Buy milk id:b"},
		{planner.KindTasks, "Buy milk id:a\nBuy bread id:a"},
		{planner.KindTasks, "Buy milk id:a " + strings.Repeat("x", maxText)},
		{planner.KindTasks, "Buy milk id:a " + strings.Repeat("x", maxBody)},
		{planner.KindEvents, "Christmas id:a"},
		{planner.KindEvents, "2026-12-25 Christmas id:a\n2026-12-26 Boxing day id:a"},
	} {
		if _, err := client.Provider(space.ID, tt.kind).Put(t.Context(), syncer.Item{ID: "a", Text: tt.text}); err == nil {
			t.Errorf("stored %.40q", tt.text)
		}
	}
	series := "2027-01-05 10:30 Sync every:tue id:a\n2027-01-13 14:00 Sync id:a replaces:2027-01-12"
	if _, err := client.Provider(space.ID, planner.KindEvents).Put(t.Context(), syncer.Item{ID: "a", Text: series}); err != nil {
		t.Error(err)
	}

	// Writing needs a revision, so that nothing is overwritten by accident.
	req, err := http.NewRequestWithContext(t.Context(), "PUT", url+"/api/spaces/"+space.ID+"/tasks/a", strings.NewReader(`{"text": "x id:a"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusPreconditionRequired {
		t.Errorf("got status %d", res.StatusCode)
	}
}

// Every route for a space must be off limits to those who aren't a member.
func TestSpaceAccess(t *testing.T) {
	s, url := start(t, Config{})
	owner, space, _ := signup(t, url)
	item, err := owner.Provider(space.ID, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "Secret id:a"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, token := signup(t, url)

	for _, credentials := range []struct {
		token string
		want  int
	}{{token, http.StatusNotFound}, {"", http.StatusUnauthorized}} {
		for _, route := range []struct{ method, path, body string }{
			{"PATCH", "", `{"name": "mine"}`},
			{"GET", "/tasks", ""},
			{"GET", "/events", ""},
			{"GET", "/tasks/a", ""},
			{"PUT", "/tasks/a", `{"text": "Changed id:a"}`},
			{"DELETE", "/tasks/a", ""},
			{"PUT", "/events/a", `{"text": "2026-12-25 Changed id:a"}`},
			{"DELETE", "/events/a", ""},
		} {
			req, err := http.NewRequestWithContext(t.Context(), route.method, url+"/api/spaces/"+space.ID+route.path, strings.NewReader(route.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("If-Match", api.ETag(item.Revision))
			if credentials.token != "" {
				req.Header.Set("Authorization", "Bearer "+credentials.token)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != credentials.want || bytes.Contains(body, []byte("Secret")) {
				t.Errorf("%s %s: got %d %s, want %d", route.method, route.path, res.StatusCode, body, credentials.want)
			}
		}
	}
	if got, err := s.database.Item(t.Context(), space.ID, planner.KindTasks, "a"); err != nil || got != item {
		t.Errorf("the item is now %+v, %v", got, err)
	}
}

func TestBackup(t *testing.T) {
	dir := t.TempDir()
	database, backup := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
	_, url := startWith(t, database, Config{})
	client, space, token := signup(t, url)
	if _, err := client.Provider(space.ID, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "Buy milk id:a"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Backup(t.Context(), database, backup); err != nil {
		t.Fatal(err)
	}
	if err := db.Backup(t.Context(), database, backup); err == nil {
		t.Error("overwrote a backup")
	}
	_, url = startWith(t, backup, Config{})
	changes, err := api.NewClient(url, token).Provider(space.ID, planner.KindTasks).Changes(t.Context(), "")
	if err != nil || len(changes.Items) != 1 {
		t.Errorf("got %+v, %v", changes, err)
	}
}

func TestTelemetry(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	reader := sdkmetric.NewManualReader()
	oldTracer, oldMeter := otel.GetTracerProvider(), otel.GetMeterProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() {
		otel.SetTracerProvider(oldTracer)
		otel.SetMeterProvider(oldMeter)
	})
	var logs bytes.Buffer
	logger, _, err := SetupTelemetry(t.Context(), &logs)
	if err != nil {
		t.Fatal(err)
	}
	s, url := start(t, Config{Logger: logger, SignupCode: "hunter2"})
	b := newBrowser(t, url)
	if err := b.SignUp(t.Context(), "Zebedee", "hunter2"); err != nil {
		t.Fatal(err)
	}
	pending, err := api.NewClient(url, "").StartLogin(t.Context(), "zeb-laptop")
	if err != nil {
		t.Fatal(err)
	}
	stranger := newBrowser(t, url) // is redirected, which puts the code in another query
	for _, b := range []*servertest.Browser{b, stranger} {
		if _, err := b.Do(t.Context(), "GET", "/device?code="+pending.Code, nil); err != nil {
			t.Fatal(err)
		}
	}
	codes := newRecoveryCodes(t, b)
	if res, err := stranger.Do(t.Context(), "POST", "/recover", neturl.Values{"code": {codes[0]}}); err != nil || res.Status != http.StatusOK {
		t.Fatalf("got %+v, %v", res, err)
	}
	b.Origin = "https://evil.example.com"
	if err := b.Use(t.Context(), "/login", b.Passkeys[0]); err == nil {
		t.Fatal("used a passkey on another site")
	}
	token := login(t, url, b)
	client := api.NewClient(url, token)
	space, err := client.CreateSpace(t.Context(), "Surprise party")
	if err != nil {
		t.Fatal(err)
	}
	tasks := client.Provider(space.ID, planner.KindTasks)
	if _, err := tasks.Put(t.Context(), syncer.Item{ID: "a", Text: "Order the cake id:a"}); err != nil {
		t.Fatal(err)
	}
	tasks.Put(t.Context(), syncer.Item{ID: "a", Text: "Order the cake id:a"}) // conflict
	tasks.Put(t.Context(), syncer.Item{ID: "b", Text: "Order the candles"})   // invalid
	s.database.Close()                                                        // makes the next request fail
	if _, err := client.Spaces(t.Context()); err == nil || strings.Contains(err.Error(), "database") {
		t.Errorf("got error %v, want one without details", err)
	}

	var metrics metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &metrics); err != nil {
		t.Fatal(err)
	}
	metricsJSON, err := json.Marshal(metrics.ScopeMetrics)
	if err != nil {
		t.Fatal(err)
	}
	spansJSON, err := json.Marshal(spans.GetSpans().Snapshots())
	if err != nil {
		t.Fatal(err)
	}
	spansJSON2, err := json.Marshal(spans.GetSpans())
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{
		"metrics": string(metricsJSON), "logs": logs.String(), "spans": string(spansJSON) + string(spansJSON2),
	}
	for signal, wants := range map[string][]string{
		"metrics": {
			"plannerd.logins", "plannerd.signups", "plannerd.items.written", "plannerd.items.conflicts",
			"http.server.request.duration", "/api/spaces/{space}/tasks/{id}",
		},
		"logs":  {"CANONICAL-REQUEST-LINE method=PUT path=/api/spaces/{space}/tasks/{id}", "trace_id=", "status=412", "status=400", "origin", "ERROR", "database is closed"},
		"spans": {"PUT /api/spaces/{space}/tasks/{id}", "db write item", "user.id"},
	} {
		for _, want := range wants {
			if !strings.Contains(all[signal], want) {
				t.Errorf("%s don't have %q", signal, want)
			}
		}
	}
	for signal, text := range all {
		for _, secret := range []string{"cake", "candles", "Surprise", "hunter2", token, "Zebedee", "zeb-laptop", pending.Code, pending.Secret, codes[0]} {
			if strings.Contains(text, secret) {
				t.Errorf("%s have %q", signal, secret)
			}
		}
	}
	if strings.Contains(all["metrics"], space.ID) {
		t.Error("metrics have the ID of a space")
	}
	if t.Failed() {
		t.Log(all)
	}
}
