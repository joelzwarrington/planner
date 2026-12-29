package server

import (
	"net/http"
	neturl "net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server/servertest"
	"joelw.dev/planner/internal/syncer"
)

func signedUpAs(t *testing.T, url, name string) (*servertest.Browser, *api.Client) {
	t.Helper()
	b := newBrowser(t, url)
	if err := b.SignUp(t.Context(), name, ""); err != nil {
		t.Fatal(err)
	}
	return b, api.NewClient(url, login(t, url, b))
}

func firstSpace(t *testing.T, client *api.Client) string {
	t.Helper()
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return spaces[0].ID
}

// newInvite returns the code of a new invite.
func newInvite(t *testing.T, b *servertest.Browser, spaceID string) string {
	t.Helper()
	res := post(t, b, "/spaces/"+spaceID+"/invites")
	match := regexp.MustCompile(regexp.QuoteMeta(serverURL) + `/join\?code=(\w+)<`).FindStringSubmatch(res.Body)
	if res.Status != http.StatusOK || match == nil {
		t.Fatalf("no invite: got %+v", res)
	}
	return match[1]
}

func userID(t *testing.T, s *Server, name string) (id string) {
	t.Helper()
	if err := s.store.db.QueryRowContext(t.Context(), "SELECT id FROM users WHERE name = ?", name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSharing(t *testing.T) {
	s, url := start(t, Config{})
	alice, aliceClient := signedUpAs(t, url, "<alice>")
	bob, bobClient := signedUpAs(t, url, "bob")
	allowMore(s)
	space := firstSpace(t, aliceClient)
	path := "/spaces/" + space
	if _, err := aliceClient.Provider(space, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "Shared id:a"}); err != nil {
		t.Fatal(err)
	}
	code := newInvite(t, alice, space)
	if res := get(t, alice, path+"/settings"); strings.Contains(res.Body, code) || !strings.Contains(res.Body, "Unused invite") {
		t.Errorf("the invite must be listed without its code: got %+v", res)
	}

	for _, page := range []string{"", "/tasks", "/events", "/settings"} {
		if res := get(t, alice, path+page); !strings.Contains(res.Body, `href="`+path+`/settings"`) {
			t.Errorf("%q doesn't link to the settings of the space", page)
		}
	}

	// Looking at an invite doesn't use it, not even as someone who can't.
	if res := get(t, alice, "/join?code="+code); res.Path != path {
		t.Errorf("the owner's own invite: got %s", res.Path)
	}
	res := get(t, bob, "/join?code="+code)
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "&lt;alice&gt;") || !strings.Contains(res.Body, "personal") {
		t.Errorf("join page: got %+v", res)
	}
	if res := get(t, bob, path+"/tasks"); res.Status != http.StatusNotFound {
		t.Errorf("before joining: got status %d", res.Status)
	}
	if res := post(t, bob, "/join", "code", code); res.Status != http.StatusOK || res.Path != path {
		t.Fatalf("joining: got %+v", res)
	}

	// The spaces have the same name, and their own comes first.
	spaces, err := bobClient.Spaces(t.Context())
	if err != nil || len(spaces) != 2 || spaces[0].Owner != "" || spaces[1].ID != space || spaces[1].Owner != "<alice>" {
		t.Fatalf("got spaces %+v, %v", spaces, err)
	}
	if res := get(t, bob, "/spaces"); !strings.Contains(res.Body, "Shared by &lt;alice&gt;") {
		t.Errorf("got %+v", res)
	}

	// Both can change items.
	tasks := bobClient.Provider(space, planner.KindTasks)
	changes, err := tasks.Changes(t.Context(), "")
	if err != nil || len(changes.Items) != 1 {
		t.Fatalf("got %+v, %v", changes, err)
	}
	item := changes.Items[0]
	item.Text = "Changed by bob id:a"
	if _, err := tasks.Put(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	if res := get(t, alice, path+"/tasks"); !strings.Contains(res.Body, "Changed by bob") {
		t.Errorf("got %+v", res)
	}

	// An invite works once.
	carol, carolClient := signedUpAs(t, url, "carol")
	allowMore(s)
	if res := post(t, carol, "/join", "code", code); res.Status != http.StatusNotFound {
		t.Errorf("a used invite: got status %d", res.Status)
	}

	// Only the owner manages the space.
	aliceID, bobID := userID(t, s, "<alice>"), userID(t, s, "bob")
	if res := get(t, bob, path+"/settings"); res.Status != http.StatusOK || !strings.Contains(res.Body, "Leave") || strings.Contains(res.Body, "invites") {
		t.Errorf("settings page of a member: got %+v", res)
	}
	for _, test := range []struct {
		browser *servertest.Browser
		want    int
	}{{bob, http.StatusForbidden}, {carol, http.StatusNotFound}} {
		for _, route := range []string{"/invites", "/invites/remove", "/members/remove"} {
			if res := post(t, test.browser, path+route, "id", aliceID); res.Status != test.want {
				t.Errorf("%s: got status %d, want %d", route, res.Status, test.want)
			}
		}
	}
	for token, want := range map[string]int{login(t, url, bob): http.StatusForbidden, login(t, url, carol): http.StatusNotFound} {
		req, err := http.NewRequestWithContext(t.Context(), "PATCH", url+"/api"+path, strings.NewReader(`{"name": "mine"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("renaming: got status %d, want %d", res.StatusCode, want)
		}
	}
	for client, want := range map[*api.Client]string{bobClient: "only the owner", carolClient: "not found"} {
		_, err := client.CreateInvite(t.Context(), space)
		wantError(t, "inviting with the API", err, want)
	}
	if res := get(t, carol, path+"/settings"); res.Status != http.StatusNotFound {
		t.Errorf("settings page of a stranger: got status %d", res.Status)
	}

	// The owner stays, but others can leave or be removed.
	if res := post(t, alice, path+"/leave"); res.Status != http.StatusConflict {
		t.Errorf("the owner leaving: got status %d", res.Status)
	}
	if res := post(t, alice, path+"/members/remove", "id", aliceID); res.Status != http.StatusNotFound {
		t.Errorf("removing the owner: got status %d", res.Status)
	}
	if res := post(t, alice, path+"/members/remove", "id", bobID); res.Status != http.StatusOK || strings.Contains(res.Body, "bob") {
		t.Errorf("removing: got %+v", res)
	}
	if _, err := tasks.Changes(t.Context(), changes.Cursor); err == nil {
		t.Error("a removed member can still sync")
	}
	if res := post(t, carol, "/join", "code", newInvite(t, alice, space)); res.Path != path {
		t.Errorf("joining: got %+v", res)
	}
	if res := post(t, carol, path+"/leave"); res.Path != "/spaces" {
		t.Errorf("leaving: got %+v", res)
	}
	if _, err := carolClient.Provider(space, planner.KindTasks).Changes(t.Context(), ""); err == nil {
		t.Error("someone who left can still sync")
	}
}

func TestInvites(t *testing.T) {
	s, url := start(t, Config{})
	alice, client := signedUpAs(t, url, "alice")
	bob, bobClient := signedUpAs(t, url, "bob")
	allowMore(s)
	space := firstSpace(t, client)
	path := "/spaces/" + space

	unusable := func(what, code string) {
		t.Helper()
		for _, res := range []servertest.Response{get(t, bob, "/join?code="+code), post(t, bob, "/join", "code", code)} {
			if res.Status != http.StatusNotFound || !strings.Contains(res.Body, "Ask for a new one") {
				t.Errorf("%s: got %+v", what, res)
			}
		}
	}
	unusable("no code", "")
	expired := newInvite(t, alice, space)
	exec(t, s, "UPDATE invites SET expires_at = ?", now())
	unusable("expired", expired)

	removed := newInvite(t, alice, space)
	var id string
	if err := s.store.db.QueryRowContext(t.Context(), "SELECT id FROM invites").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if res := post(t, bob, "/spaces/"+firstSpace(t, bobClient)+"/invites/remove", "id", id); res.Status != http.StatusNotFound {
		t.Errorf("removing an invite to another space: got status %d", res.Status)
	}
	if res := post(t, alice, path+"/invites/remove", "id", id); res.Status != http.StatusOK || strings.Contains(res.Body, "Unused invite") {
		t.Errorf("removing: got %+v", res)
	}
	unusable("removed", removed)

	// Someone who is signed out comes back to the invite.
	code := newInvite(t, alice, space)
	if res, want := get(t, newBrowser(t, url), "/join?code="+code), "/login?"+(neturl.Values{"next": {"/join?code=" + code}}).Encode(); res.Path != want {
		t.Errorf("signed out: got %s, want %s", res.Path, want)
	}
	const invited = "You're invited to join personal"
	for _, page := range []string{"/login", "/register"} {
		for next, want := range map[string]bool{"/join?code=" + code: true, "/join?code=" + removed: false, "/settings": false} {
			res := get(t, newBrowser(t, url), page+"?"+neturl.Values{"next": {next}}.Encode())
			if got := strings.Contains(res.Body, invited) && strings.Contains(res.Body, "<strong>alice</strong>"); res.Status != http.StatusOK || got != want {
				t.Errorf("%s before %s: got status %d, invited %t", page, next, res.Status, got)
			}
		}
	}

	for range maxInvites - 1 {
		newInvite(t, alice, space)
	}
	if res := post(t, alice, path+"/invites"); res.Status != http.StatusForbidden || !strings.Contains(res.Body, "too many") {
		t.Errorf("too many invites: got %+v", res)
	}

	// Limits don't use up the invite.
	allowMore(s)
	for i := range maxSpaces - 1 {
		if _, err := bobClient.CreateSpace(t.Context(), strings.Repeat("b", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if res := post(t, bob, "/join", "code", code); res.Status != http.StatusForbidden || !strings.Contains(res.Body, "too many spaces") {
		t.Errorf("too many spaces: got %+v", res)
	}
	if res := get(t, bob, "/join?code="+code); res.Status != http.StatusOK {
		t.Errorf("after failing to join: got status %d", res.Status)
	}

	forgetPasskeyUse(t, s)
	if res := post(t, alice, path+"/invites"); res.Status != http.StatusForbidden || !strings.Contains(res.Body, "passkey") {
		t.Errorf("without a passkey: got %+v", res)
	}
}

// Databases from before invites keep what they have.
func TestUpgradeDatabase(t *testing.T) {
	name := filepath.Join(t.TempDir(), "old.db")
	s, url := start(t, Config{Database: name})
	_, client := signedUpAs(t, url, "alice")
	space := firstSpace(t, client)
	exec(t, s, "DROP TABLE invites")
	exec(t, s, "PRAGMA user_version = 2")

	s, url = start(t, Config{Database: name})
	b := newBrowser(t, url)
	if err := b.SignUp(t.Context(), "bob", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.store.createInvite(t.Context(), space); err != nil {
		t.Error(err)
	}
	var version int
	if err := s.store.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Errorf("got version %d, %v", version, err)
	}
}
