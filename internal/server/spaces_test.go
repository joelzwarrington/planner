package server

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/syncer"
)

func TestSpacePages(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID
	for kind, empty := range map[string]string{"tasks": "No open tasks", "events": "No events"} {
		if res := get(t, b, path+"/"+kind); res.Status != http.StatusOK || !strings.Contains(res.Body, empty) {
			t.Errorf("empty %s: got %+v", kind, res)
		}
	}
	today := planner.FormatDate(planner.Today())
	for kind, text := range map[string]string{
		planner.KindTasks:  "(A) <b>Secret +Home id:a",
		planner.KindEvents: today + " <b>Secret +Home every:day id:a",
	} {
		if _, err := client.Provider(spaces[0].ID, kind).Put(t.Context(), syncer.Item{ID: "a", Text: text}); err != nil {
			t.Fatal(err)
		}
		res := get(t, b, path+"/"+kind)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "&lt;b&gt;Secret") || strings.Contains(res.Body, "id:a") {
			t.Errorf("%s: got %+v", kind, res)
		}
	}

	allowMore(s)
	other, stranger := signedUp(t, url), newBrowser(t, url)
	for _, kind := range []string{"tasks", "events"} {
		if res := get(t, other, path+"/"+kind); res.Status != http.StatusNotFound || strings.Contains(res.Body, "Secret") {
			t.Errorf("%s as another user: got %+v", kind, res)
		}
		if res := get(t, stranger, path+"/"+kind); !strings.HasPrefix(res.Path, "/login?next=%2Fspaces%2F") {
			t.Errorf("%s when signed out: got %s", kind, res.Path)
		}
	}
	if res := get(t, other, "/spaces"); strings.Contains(res.Body, spaces[0].ID) {
		t.Error("the spaces of another user are listed")
	}
}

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
		{path + "/tasks", "&lt;work&gt;", "/tasks"},
		{path + "/tasks/edit?id=a", "&lt;work&gt;", "/tasks"},
		{path + "/events", "&lt;work&gt;", "/events"},
		{"/spaces", "Choose a space", ""},
		{"/settings", "Choose a space", ""},
	} {
		res := get(t, b, test.path)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "<span>"+test.label+"</span></summary>") {
			t.Errorf("%s: the menu isn't labelled %s: %+v", test.path, test.label, res)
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

func TestAddTasks(t *testing.T) {
	now := time.Date(2026, 12, 21, 23, 0, 0, 0, time.FixedZone("", -7*3600))
	var p itemsPage
	if err := p.addTasks(strings.Join([]string{
		"No date",
		"(B) Later due:2027-02-01",
		"(B) Tomorrow due:2026-12-22 @home +House",
		"(B) Whenever",
		"(A) Overdue due:2026-12-20",
		"(A) Now due:2026-12-21",
		"x 2026-12-01 2026-11-01 Older",
		"x 2026-12-02 Newer",
	}, "\n"), now); err != nil {
		t.Fatal(err)
	}
	want := itemsPage{
		Summary: "6 open · 1 overdue",
		Empty:   "No open tasks.",
		Groups: []itemGroup{
			{"Priority A", []itemRow{
				{Priority: "A", Title: "Overdue", When: "Late · Dec 20", Late: true},
				{Priority: "A", Title: "Now", When: "Today"},
			}},
			{"Priority B", []itemRow{
				{Priority: "B", Title: "Tomorrow", Details: "+House @home", When: "Tue, Dec 22"},
				{Priority: "B", Title: "Later", When: "Feb 1, 2027"},
				{Priority: "B", Title: "Whenever"},
			}},
			{"No priority", []itemRow{{Title: "No date"}}},
		},
		Done: []itemRow{{Done: true, Title: "Newer", When: "Done Dec 2"}, {Done: true, Title: "Older", When: "Done Dec 1"}},
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got  %+v\nwant %+v", p, want)
	}
}

func TestAddEvents(t *testing.T) {
	text := strings.Join([]string{
		"2026-12-20 Over",
		"2026-12-19..2026-12-23 Trip",
		"2026-12-21 Today",
		"2026-12-14 10:30-11:00 Sync every:mon until:2026-12-28 id:s",
		"2026-12-22 14:00 Moved id:s replaces:2026-12-21",
		"2026-12-22 23:00..2026-12-23 01:00 Party @bar",
		"2027-01-19 Last day",
		"2027-01-20 Too late",
	}, "\n")
	for _, zone := range []string{"America/Edmonton", "Pacific/Auckland"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		var p itemsPage
		if err := p.addEvents(text, time.Date(2026, 12, 21, 23, 0, 0, 0, loc), ""); err != nil {
			t.Fatal(err)
		}
		want := []itemGroup{
			{"Today · Mon, Dec 21", []itemRow{{Title: "Trip", When: "Until Dec 23"}, {Title: "Today", When: "All day"}}},
			{"Tomorrow · Tue, Dec 22", []itemRow{
				{Title: "Moved", When: "14:00"},
				{Title: "Party", Details: "@bar", When: "23:00 – Dec 23 01:00"},
			}},
			{"Mon, Dec 28", []itemRow{{Title: "Sync", When: "10:30–11:00"}}},
			{"Tue, Jan 19", []itemRow{{Title: "Last day", When: "All day"}}},
		}
		if !reflect.DeepEqual(p.Groups, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", zone, p.Groups, want)
		}
	}

	// Events with a time zone are shown in the browser's.
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	var p itemsPage
	if err := p.addEvents("2026-12-22 01:00 Call tz:Europe/Paris", time.Date(2026, 12, 21, 9, 0, 0, 0, loc), ""); err != nil {
		t.Fatal(err)
	}
	want := []itemGroup{{"Today · Mon, Dec 21", []itemRow{{Title: "Call", When: "19:00"}}}}
	if !reflect.DeepEqual(p.Groups, want) {
		t.Errorf("got %+v, want %+v", p.Groups, want)
	}
}
