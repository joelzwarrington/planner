package server

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	neturl "net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/server/servertest"
)

func get(t *testing.T, b *servertest.Browser, path string) servertest.Response {
	t.Helper()
	res, err := b.Do(t.Context(), "GET", path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// post submits a form, given its fields as names and values.
func post(t *testing.T, b *servertest.Browser, path string, fields ...string) servertest.Response {
	t.Helper()
	form := neturl.Values{}
	for i := 0; i < len(fields); i += 2 {
		form.Set(fields[i], fields[i+1])
	}
	res, err := b.Do(t.Context(), "POST", path, form)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func signedUp(t *testing.T, url string) *servertest.Browser {
	t.Helper()
	b := newBrowser(t, url)
	if err := b.SignUp(t.Context(), "joel", ""); err != nil {
		t.Fatal(err)
	}
	return b
}

func newRecoveryCodes(t *testing.T, b *servertest.Browser) []string {
	t.Helper()
	res := post(t, b, "/settings/recovery-codes")
	codes := regexp.MustCompile(`\b\w{4}-\w{4}-\w{4}-\w{4}\b`).FindAllString(res.Body, -1)
	if res.Status != http.StatusOK || len(codes) != recoveryCodes {
		t.Fatalf("got status %d and codes %v", res.Status, codes)
	}
	return codes
}

func exec(t *testing.T, s *Server, query string, args ...any) {
	t.Helper()
	if _, err := s.store.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// forgetPasskeyUse makes it too long ago that users used their passkeys.
func forgetPasskeyUse(t *testing.T, s *Server) {
	t.Helper()
	exec(t, s, "UPDATE sessions SET verified_at = ? WHERE verified_at != ''", formatTime(time.Now().Add(-verifiedLifetime-time.Second)))
}

// allowMore resets the rate limit, for tests with many requests.
func allowMore(s *Server) {
	s.limiter.mu.Lock()
	defer s.limiter.mu.Unlock()
	clear(s.limiter.clients)
}

func wantError(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: got error %v, want %q", what, err, want)
	}
}

func TestSignUp(t *testing.T) {
	_, url := start(t, Config{SignupCode: "secret", MaxUsers: 1})
	b := newBrowser(t, url)
	wantError(t, "wrong code", b.SignUp(t.Context(), "joel", "wrong"), "signup code")
	wantError(t, "no name", b.SignUp(t.Context(), " ", "secret"), "name")
	if res := get(t, b, "/"); res.Path != "/" || !strings.Contains(res.Body, "Sign up") || !strings.Contains(res.Body, "/install.sh | sh") {
		t.Errorf("signed out home page: got %+v", res)
	}
	if res := get(t, b, "/install.sh"); res.Status != http.StatusOK || !strings.HasPrefix(res.Body, "#!/bin/sh") {
		t.Errorf("install script: got %+v", res)
	}
	if err := b.SignUp(t.Context(), "<b>joel", "secret"); err != nil {
		t.Fatal(err)
	}
	if res := get(t, b, "/"); res.Path != "/spaces" || !strings.Contains(res.Body, "personal") {
		t.Errorf("got %+v", res)
	}
	if res := get(t, b, "/settings"); res.Path != "/settings" || !strings.Contains(res.Body, "&lt;b&gt;joel") || !strings.Contains(res.Body, "Safari on Mac") {
		t.Errorf("got %+v", res)
	}
	wantError(t, "too many users", newBrowser(t, url).SignUp(t.Context(), "bob", "secret"), "new accounts")
}

func TestSignInPages(t *testing.T) {
	_, url := start(t, Config{SignupCode: "secret"})
	b := newBrowser(t, url)
	signIn := get(t, b, "/login?next=/settings")
	if signIn.Status != http.StatusOK || !strings.Contains(signIn.Body, `data-passkey="login"`) || strings.Contains(signIn.Body, `data-passkey="register"`) ||
		!strings.Contains(signIn.Body, `href="/register?next=%2fsettings"`) {
		t.Errorf("login page: got %+v", signIn)
	}
	register := get(t, b, "/register")
	if register.Status != http.StatusOK || !strings.Contains(register.Body, `data-passkey="register"`) || !strings.Contains(register.Body, `name="code"`) {
		t.Errorf("register page: got %+v", register)
	}
	if err := b.SignUp(t.Context(), "joel", "secret"); err != nil {
		t.Fatal(err)
	}
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantNext := func(path, want string) {
		t.Helper()
		if res := get(t, b, path); res.Path != want {
			t.Errorf("%s when signed in went to %s, not %s", path, res.Path, want)
		}
	}
	if res := post(t, b, "/settings/recovery-codes", "next", "/spaces"); !strings.Contains(res.Body, `href="/spaces/`+spaces[0].ID+`"`) {
		t.Errorf("the recovery codes don't link to the space: got %+v", res)
	}
	for _, path := range []string{"/login", "/login?next=/spaces", "/register", "/recover"} {
		wantNext(path, "/spaces/"+spaces[0].ID)
	}
	wantNext("/login?next=/settings", "/settings")
	if _, err := client.CreateSpace(t.Context(), "work"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/login", "/register", "/recover"} {
		wantNext(path, "/spaces")
	}
}

func TestSignIn(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	if res := post(t, b, "/signout", "next", "/device?code=BCDFGHJK"); res.Path != "/login?next="+neturl.QueryEscape("/device?code=BCDF-GHJK") {
		t.Errorf("signing out to use another account: got %+v", res)
	}
	if res := post(t, b, "/signout"); res.Path != "/login" {
		t.Errorf("signing out went to %s", res.Path)
	}
	if res := get(t, b, "/settings"); res.Path != "/login?next=%2Fsettings" {
		t.Errorf("still signed in after signing out: got %s", res.Path)
	}

	p := b.Passkeys[0]
	assertion, err := b.Assertion(t.Context(), "/login", p)
	if err != nil {
		t.Fatal(err)
	}
	// The ceremony belongs to the browser that began it.
	wantError(t, "another browser", newBrowser(t, url).Finish(t.Context(), "/login", assertion), "too long")
	if err := b.Finish(t.Context(), "/login", assertion); err != nil {
		t.Fatal(err)
	}
	if res := get(t, b, "/settings"); res.Path != "/settings" {
		t.Errorf("not signed in: got %s", res.Path)
	}
	wantError(t, "replay", b.Finish(t.Context(), "/login", assertion), "too long")

	b.Unverified = true
	wantError(t, "unverified user", b.Use(t.Context(), "/login", p), "wasn't accepted")
	b.Unverified = false
	b.Origin = "https://evil.example.com"
	wantError(t, "another site", b.Use(t.Context(), "/login", p), "wasn't accepted")
	b.Origin = serverURL

	// A signature by another key.
	other := signedUp(t, url)
	forged := *other.Passkeys[0]
	forged.ID = p.ID
	wantError(t, "forged", b.Use(t.Context(), "/login", &forged), "wasn't accepted")

	exec(t, s, "UPDATE sessions SET expires_at = ?", formatTime(time.Now().Add(-time.Second)))
	if res := get(t, b, "/settings"); !strings.HasPrefix(res.Path, "/login") {
		t.Errorf("an expired session works: got %s", res.Path)
	}
}

func TestLogin(t *testing.T) {
	s, url := start(t, Config{})
	client := api.NewClient(url, "")
	begin := func() api.PendingLogin {
		t.Helper()
		pending, err := client.StartLogin(t.Context(), "<i>laptop")
		if err != nil {
			t.Fatal(err)
		}
		return pending
	}
	b := signedUp(t, url)
	pending := begin()
	if l, err := client.PollLogin(t.Context(), pending.Secret); err != nil || l.Token != "" {
		t.Errorf("before approval: got %+v, %v", l, err)
	}
	if _, err := client.PollLogin(t.Context(), pending.Code); err == nil {
		t.Error("polled with the code")
	}

	// Signing in goes back to the page.
	link := strings.TrimPrefix(api.DeviceURL(serverURL, pending.Code), serverURL)
	stranger := newBrowser(t, url)
	res := get(t, stranger, link)
	if res.Path != "/login?next="+neturl.QueryEscape(link) || strings.Contains(res.Body, "laptop") {
		t.Errorf("got %+v", res)
	}
	if err := stranger.Approve(t.Context(), pending.Code); err == nil {
		t.Error("approved without signing in")
	}
	// The code can be typed in other ways.
	res = get(t, b, "/device?code="+strings.ToLower(strings.ReplaceAll(pending.Code, "-", "")))
	for _, want := range []string{pending.Code, "&lt;i&gt;laptop", "127.0.0.1", "joel", "personal"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the page doesn't have %q", want)
		}
	}

	forgetPasskeyUse(t, s)
	if err := b.Approve(t.Context(), pending.Code); err == nil {
		t.Error("approved without a passkey")
	}
	if err := b.Use(t.Context(), "/verify", b.Passkeys[0]); err != nil {
		t.Fatal(err)
	}
	res = post(t, b, "/device", "code", pending.Code, "decision", "approve")
	if !strings.HasPrefix(res.Path, "/spaces/") || !strings.Contains(res.Body, "Computer authorized") {
		t.Fatalf("approving: got %+v", res)
	}
	if res := get(t, b, res.Path); strings.Contains(res.Body, "Computer authorized") {
		t.Error("the notice is shown twice")
	}
	if err := b.Approve(t.Context(), pending.Code); err == nil {
		t.Error("approved twice")
	}
	l, err := client.PollLogin(t.Context(), pending.Secret)
	if err != nil || l.Token == "" || l.Account != "joel" {
		t.Fatalf("got %+v, %v", l, err)
	}
	if _, err := client.PollLogin(t.Context(), pending.Secret); err == nil {
		t.Error("got a token twice")
	}

	// Removing the computer makes its token stop working.
	logged := api.NewClient(url, l.Token)
	if _, err := logged.Spaces(t.Context()); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := s.store.db.QueryRow("SELECT id FROM tokens").Scan(&id); err != nil {
		t.Fatal(err)
	}
	allowMore(s)
	if res := post(t, signedUp(t, url), "/settings/computers/remove", "id", id); res.Status != http.StatusNotFound {
		t.Errorf("another user removed the computer: got status %d", res.Status)
	}
	if res := post(t, b, "/settings/computers/remove", "id", id); res.Status != http.StatusOK || strings.Contains(res.Body, "laptop") {
		t.Errorf("got %+v", res)
	}
	if _, err := logged.Spaces(t.Context()); err != api.ErrUnauthorized {
		t.Errorf("removed computer: got error %v", err)
	}

	pending = begin()
	if _, err := api.NewClient(url, login(t, url, b)).CreateSpace(t.Context(), "work"); err != nil {
		t.Fatal(err)
	}
	if res := post(t, b, "/device", "code", pending.Code, "decision", "deny"); res.Path != "/spaces" || !strings.Contains(res.Body, "Login canceled") {
		t.Errorf("denying: got %+v", res)
	}
	_, err = client.PollLogin(t.Context(), pending.Secret)
	wantError(t, "denied", err, "denied")

	pending = begin()
	exec(t, s, "UPDATE cli_logins SET expires_at = ?", formatTime(time.Now().Add(-time.Second)))
	if err := b.Approve(t.Context(), pending.Code); err == nil {
		t.Error("approved an expired login")
	}
	_, err = client.PollLogin(t.Context(), pending.Secret)
	wantError(t, "expired", err, "expired")
}

func TestRecovery(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	old := newRecoveryCodes(t, b)[0]
	codes := newRecoveryCodes(t, b)

	lost := newBrowser(t, url) // without the passkey
	for _, code := range []string{"", "XXXX-XXXX-XXXX-XXXX", old} {
		if res := post(t, lost, "/recover", "code", code); res.Status != http.StatusUnauthorized {
			t.Errorf("recovered with %q: got status %d", code, res.Status)
		}
	}
	res := post(t, lost, "/recover", "code", strings.ToLower(codes[0]), "next", "/device?code=BCDF-GHJK")
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `data-passkey="add"`) || res.Path != "/recover?next="+neturl.QueryEscape("/device?code=BCDF-GHJK") {
		t.Errorf("got %+v", res)
	}
	if res := post(t, newBrowser(t, url), "/recover", "code", codes[0]); res.Status != http.StatusUnauthorized {
		t.Errorf("used a code twice: got status %d", res.Status)
	}

	// Until there's a passkey, nothing else works.
	allowMore(s)
	pending, err := api.NewClient(url, "").StartLogin(t.Context(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if res := get(t, lost, "/settings"); !strings.HasPrefix(res.Path, "/recover") {
		t.Errorf("got %s", res.Path)
	}
	for _, path := range []string{"/device", "/settings/recovery-codes", "/settings/passkeys/remove", "/settings/computers/remove", "/verify/begin", "/verify/finish"} {
		if res := post(t, lost, path, "code", pending.Code, "decision", "approve"); res.Status != http.StatusForbidden {
			t.Errorf("%s: got status %d", path, res.Status)
		}
	}
	if err := lost.Create(t.Context(), "/passkeys", nil); err != nil {
		t.Fatal(err)
	}
	if res := get(t, lost, "/settings"); res.Path != "/settings" || !strings.Contains(res.Body, "You have 9 left") {
		t.Errorf("got %+v", res)
	}
	if err := lost.Approve(t.Context(), pending.Code); err != nil {
		t.Error(err)
	}

	// It's signed in now, so another code isn't needed and stays valid.
	if res := post(t, lost, "/recover", "code", codes[1], "next", "/settings"); res.Path != "/settings" || !strings.Contains(res.Body, "You have 9 left") {
		t.Errorf("recovered when signed in: got %+v", res)
	}
}

func TestPasskeys(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	first := b.Passkeys[0]
	if res := post(t, b, "/settings/passkeys/remove", "id", encodeID(first.ID)); res.Status != http.StatusConflict {
		t.Errorf("removing the only passkey: got status %d", res.Status)
	}
	phone := newBrowser(t, url)
	if err := phone.Use(t.Context(), "/login", first); err != nil {
		t.Fatal(err)
	}

	forgetPasskeyUse(t, s)
	wantError(t, "without a passkey", b.Create(t.Context(), "/passkeys", nil), "passkey first")
	for _, path := range []string{"/settings/recovery-codes", "/settings/passkeys/remove"} {
		if res := post(t, b, path); res.Status != http.StatusForbidden {
			t.Errorf("%s without a passkey: got status %d", path, res.Status)
		}
	}
	stranger := signedUp(t, url)
	forgetPasskeyUse(t, s)
	if err := b.Use(t.Context(), "/verify", stranger.Passkeys[0]); err == nil {
		t.Error("verified with the passkey of another user")
	}
	if err := b.Use(t.Context(), "/verify", first); err != nil {
		t.Fatal(err)
	}
	if err := b.Create(t.Context(), "/passkeys", nil); err != nil {
		t.Fatal(err)
	}

	allowMore(s)
	if err := stranger.Use(t.Context(), "/verify", stranger.Passkeys[0]); err != nil {
		t.Fatal(err)
	}
	if res := post(t, stranger, "/settings/passkeys/remove", "id", encodeID(first.ID)); res.Status != http.StatusNotFound {
		t.Errorf("removing the passkey of another user: got status %d", res.Status)
	}
	if res := post(t, b, "/settings/passkeys/remove", "id", encodeID(first.ID)); res.Status != http.StatusOK || res.Path != "/settings" {
		t.Errorf("removing a passkey: got %+v", res)
	}
	if res := get(t, phone, "/settings"); !strings.HasPrefix(res.Path, "/login") {
		t.Error("a browser is signed in with a passkey that was removed")
	}
	if err := phone.Use(t.Context(), "/login", first); err == nil {
		t.Error("signed in with a passkey that was removed")
	}
	if err := phone.Use(t.Context(), "/login", b.Passkeys[1]); err != nil {
		t.Error(err)
	}
}

func TestRateLimit(t *testing.T) {
	_, url := start(t, Config{})
	b := newBrowser(t, url)
	for range limitBurst {
		post(t, b, "/recover", "code", "wrong")
	}
	if res := post(t, b, "/recover", "code", "wrong"); res.Status != http.StatusTooManyRequests {
		t.Errorf("got status %d", res.Status)
	}
	// CLIs that wait for approval don't use up the limit.
	if _, err := api.NewClient(url, "").PollLogin(t.Context(), "wrong"); err == nil || err == api.ErrTooManyRequests {
		t.Errorf("got error %v", err)
	}
}

func TestWebSecurity(t *testing.T) {
	_, url := start(t, Config{})
	b := newBrowser(t, url)
	for _, path := range []string{"/", "/login", "/register", "/device", "/recover", "/static/passkeys.js"} {
		if csp := get(t, b, path).Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s has policy %q", path, csp)
		}
	}

	req, err := http.NewRequestWithContext(t.Context(), "POST", url+"/login/begin", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cookie := res.Header.Get("Set-Cookie")
	for _, want := range []string{"__Host-", "HttpOnly", "Secure", "SameSite=Lax"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("cookie %q doesn't have %s", cookie, want)
		}
	}
	for site, want := range map[string]int{"cross-site": http.StatusForbidden, "same-site": http.StatusForbidden, "same-origin": http.StatusOK} {
		req := req.Clone(t.Context())
		req.Body = http.NoBody
		req.ContentLength = 0
		req.Method, req.URL.Path = "POST", "/signout"
		req.Header.Set("Sec-Fetch-Site", site)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: got status %d", site, res.StatusCode)
		}
	}

	for next, want := range map[string]string{
		"/device?code=bcdfghjk&x=y":       "/device?code=BCDF-GHJK",
		"/device":                         "/device",
		"/settings":                       "/settings",
		"/join?code=ABC%26&x=y":           "/join?code=ABC%26",
		"/spaces/A/tasks":                 "/spaces/A/tasks",
		"/spaces/..//evil.example.com":    "/spaces",
		"":                                "/spaces",
		"/signout":                        "/spaces",
		"//evil.example.com/device":       "/spaces",
		"https://evil.example.com/device": "/spaces",
		"//evil.example.com/spaces/A":     "/spaces",
		`/\evil.example.com/device`:       "/spaces",
		"javascript:alert(1)":             "/spaces",
	} {
		if got := safeNext(next); got != want {
			t.Errorf("next %q: got %q, want %q", next, got, want)
		}
	}
}

// A database that isn't usable anymore must be left alone.
func TestOldDatabase(t *testing.T) {
	name := filepath.Join(t.TempDir(), "old.db")
	s, _ := start(t, Config{Database: name})
	exec(t, s, "PRAGMA user_version = 1")
	_, err := openStore(t.Context(), name)
	wantError(t, "old database", err, "start with a new file")
}

func TestRequestLogs(t *testing.T) {
	var logs bytes.Buffer
	_, url := start(t, Config{Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	stranger, b := newBrowser(t, url), signedUp(t, url)
	for _, test := range []struct {
		browser      *servertest.Browser
		method, path string
		status       int
		allow, body  string
	}{
		{stranger, "GET", "/", http.StatusOK, "", "Sign up"},
		{stranger, "GET", "/lorem-ipsum", http.StatusNotFound, "", "Sign in"},
		{b, "GET", "/lorem-ipsum", http.StatusNotFound, "", "Sign out"},
		{b, "GET", "/lorem%0Aipsum", http.StatusNotFound, "", "Sign out"},
		{b, "GET", "/signout", http.StatusMethodNotAllowed, "POST", "method"},
		{b, "GET", "/api/lorem-ipsum", http.StatusNotFound, "", `{"error":"`},
		{b, "GET", "/api/token", http.StatusMethodNotAllowed, "DELETE", `{"error":"`},
		{b, "POST", "/api/spaces/a/tasks/b", http.StatusMethodNotAllowed, "GET, PUT, DELETE", `{"error":"`},
	} {
		logs.Reset()
		res, err := test.browser.Do(t.Context(), test.method, test.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != test.status || res.Header.Get("Allow") != test.allow || !strings.Contains(res.Body, test.body) {
			t.Errorf("%s %s: got %+v", test.method, test.path, res)
		}
		want := fmt.Sprintf("method=%s path=%s status=%d", test.method, test.path, test.status)
		if got := logs.String(); !strings.Contains(got, want) {
			t.Errorf("%s %s: got logs %q, want %q", test.method, test.path, got, want)
		}
	}
}

func TestPasskeyDomain(t *testing.T) {
	_, url := start(t, Config{PasskeyDomain: "Example.com"})
	b := signedUp(t, url)
	if err := b.Use(t.Context(), "/login", b.Passkeys[0]); err != nil {
		t.Error(err)
	}

	for _, tt := range []struct {
		domain, want string
	}{
		{"", "planner.example.com"},
		{"planner.example.com", "planner.example.com"},
		{"example.com", "example.com"},
		{"com", ""},
		{"ample.com", ""},
		{"other.com", ""},
		{"www.planner.example.com", ""},
		{".example.com", ""},
	} {
		w, err := newWebAuthn(serverURL, tt.domain)
		if tt.want == "" {
			if err == nil {
				t.Errorf("%q: got no error", tt.domain)
			}
		} else if err != nil || w.Config.RPID != tt.want {
			t.Errorf("%q: got %v, %v, want %s", tt.domain, w, err, tt.want)
		}
	}
}
