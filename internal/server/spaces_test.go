package server

import (
	"net/http"
	"strings"
	"testing"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

func TestSpaceMenu(t *testing.T) {
	_, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	work, err := client.CreateSpace(t.Context(), "<work>")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Provider(work.ID, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "Task id:a"}); err != nil {
		t.Fatal(err)
	}
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + work.ID
	for _, test := range []struct{ path, label, suffix string }{
		{path, "&lt;work&gt;", ""},
		{path + "/calendar", "&lt;work&gt;", "/calendar"},
		{path + "/tasks/edit?id=a", "&lt;work&gt;", ""},
		{"/spaces", "Choose a space", ""},
		{"/settings", "Choose a space", ""},
	} {
		res := get(t, b, test.path)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "<span>"+test.label+"</span></summary>") {
			t.Errorf("%s: the menu isn't labelled %s: %+v", test.path, test.label, res)
		}
		inView := strings.HasPrefix(test.path, path)
		if _, body, _ := strings.Cut(res.Body, "<body>"); strings.HasPrefix(strings.TrimSpace(body), `<a class="skip`) != inView {
			t.Errorf("%s: whether it starts with a link to skip to the items isn't %t", test.path, inView)
		}
		if strings.Contains(res.Body, `id="show-help"`) != inView || strings.Contains(res.Body, `<dialog id="help"`) != inView {
			t.Errorf("%s: whether it has a button for the keys isn't %t", test.path, inView)
		}
		if !strings.Contains(res.Body, `href="/spaces">All spaces</a>`) {
			t.Errorf("%s: the menu doesn't link to all spaces", test.path)
		}
		for _, space := range spaces {
			link := `<li><a href="/spaces/` + space.ID + test.suffix + `"`
			if space.ID == work.ID && strings.HasPrefix(test.path, path) {
				link += ` aria-current="true"`
			}
			if !strings.Contains(res.Body, link+">") {
				t.Errorf("%s: missing %s>", test.path, link)
			}
		}
	}
	if res := get(t, newBrowser(t, url), "/login"); strings.Contains(res.Body, "space-menu") {
		t.Error("the menu is shown when signed out")
	}
}

func TestAddSpace(t *testing.T) {
	_, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))

	res := post(t, b, "/spaces", "name", " <work> ")
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 2 || spaces[1].Name != "<work>" {
		t.Fatalf("got spaces %v", spaces)
	}
	if res.Status != http.StatusOK || res.Path != "/spaces/"+spaces[1].ID {
		t.Errorf("got status %d at %s", res.Status, res.Path)
	}

	fails := func(name, value string, status int, want string) {
		t.Helper()
		res := post(t, b, "/spaces", "name", name)
		if res.Status != status || !strings.Contains(res.Body, want) || !strings.Contains(res.Body, `value="`+value+`"`) {
			t.Errorf("%q: got %+v", name, res)
		}
	}
	fails(" ", " ", http.StatusBadRequest, "1 to 100 characters")
	fails(strings.Repeat("a", maxName+1), strings.Repeat("a", maxName+1), http.StatusBadRequest, "1 to 100 characters")
	fails("<work>", "&lt;work&gt;", http.StatusConflict, "already have a space")
	for i := len(spaces); i < db.MaxSpaces; i++ {
		if _, err := client.CreateSpace(t.Context(), strings.Repeat("b", i)); err != nil {
			t.Fatal(err)
		}
	}
	fails("more", "more", http.StatusForbidden, "more than 50 spaces")
	if spaces, err = client.Spaces(t.Context()); err != nil || len(spaces) != db.MaxSpaces {
		t.Errorf("got %d spaces, %v", len(spaces), err)
	}

	if res := post(t, newBrowser(t, url), "/spaces", "name", "x"); res.Status != http.StatusUnauthorized {
		t.Errorf("signed out: got status %d", res.Status)
	}
}
