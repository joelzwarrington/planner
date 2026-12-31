package server

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

func TestListPage(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID
	if res := get(t, b, path); res.Status != http.StatusOK || !strings.Contains(res.Body, "Nothing planned") {
		t.Errorf("empty: got %+v", res)
	}
	today := planner.FormatDate(planner.Today())
	for kind, text := range map[string]string{
		planner.KindTasks:  "(A) <b>Task +Home url:https://example.com/a id:a",
		planner.KindEvents: today + " <b>Event +Home every:day url:https://example.com/a id:a",
	} {
		item, err := client.Provider(spaces[0].ID, kind).Put(t.Context(), syncer.Item{ID: "a", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		res := get(t, b, path)
		for _, want := range []string{"&lt;b&gt;", `data-revision="` + item.Revision + `"`, `href="` + path + "/" + kind + `/a"`, `<a href="https://example.com/a"`, `data-name="&#43;Home"`, `data-names="&#43;Home"`} {
			if !strings.Contains(res.Body, want) {
				t.Errorf("%s: %s isn't on the page", kind, want)
			}
		}
		if strings.Contains(res.Body, ">Edit</a>") {
			t.Errorf("%s: it has a link besides its title", kind)
		}
		if strings.Contains(res.Body, "id:a") {
			t.Errorf("%s: got %+v", kind, res)
		}
		// These used to have their own lists.
		if res := get(t, b, path+"/"+kind); res.Path != path {
			t.Errorf("%s: got %s", kind, res.Path)
		}
	}
	if res := get(t, b, path+"?date=2030-02-03"); lineIn(t, res) != "2030-02-03 " || !strings.Contains(res.Body, "Add event") {
		t.Errorf("a new event on a date: got %+v", res)
	}

	allowMore(s)
	if res := get(t, signedUp(t, url), path); res.Status != http.StatusNotFound || strings.Contains(res.Body, "Task") {
		t.Errorf("as another user: got %+v", res)
	}
	if res := get(t, newBrowser(t, url), path); !strings.HasPrefix(res.Path, "/login?next=%2Fspaces%2F") {
		t.Errorf("when signed out: got %s", res.Path)
	}
}

func TestListFill(t *testing.T) {
	events := strings.Join([]string{
		"2026-12-20 Over",
		"2026-12-19..2026-12-23 Trip",
		"2026-12-14 10:30-11:00 Sync every:mon until:2026-12-28 id:s",
		"2026-12-22 14:00 Moved id:s replaces:2026-12-21",
		"2026-12-21 23:30..2026-12-22 01:00 Party @bar",
		"2027-01-19 Last day loc:Here status:tentative +End",
		"2027-01-20 Too late id:late",
	}, "\n")
	tasks := strings.Join([]string{
		"No date",
		"(B) Now due:2026-12-21",
		"(A) Overdue due:2026-12-20 +House id:t",
		"Far due:2027-06-01",
		"x 2026-12-01 2026-11-01 Older",
		"x 2026-12-02 Newer +Old",
	}, "\n")
	for _, zone := range []string{"America/Edmonton", "Pacific/Auckland"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		p := listPage{Space: api.Space{ID: "s"}}
		if err := p.fill(events, tasks, time.Date(2026, 12, 21, 23, 0, 0, 0, loc), planner.Clock24, "late"); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(p.Notice, "Saved Too late on Jan 20, 2027") {
			t.Errorf("%s: got notice %q", zone, p.Notice)
		}
		sync := itemRef{Kind: "events", ID: "s", Path: "/spaces/s/events/s", Href: "/spaces/s/events/s", Repeats: true}
		moved := itemRef{Kind: "events", ID: "s", Replaces: "2026-12-21", Path: "/spaces/s/events/s", Href: "/spaces/s/events/s?replaces=2026-12-21"}
		event, task := itemRef{Kind: "events"}, itemRef{Kind: "tasks"}
		want := []itemGroup{
			{"Overdue · 1", []itemRow{{
				itemRef:  itemRef{Kind: "tasks", ID: "t", Path: "/spaces/s/tasks/t", Href: "/spaces/s/tasks/t"},
				Priority: "A", Title: "Overdue", Details: "+House", Names: []string{"+House"}, When: "Late · Dec 20", Late: true,
			}}},
			{"Today · Mon, Dec 21", []itemRow{
				{itemRef: event, Title: "Trip", When: "Until Dec 23"},
				{itemRef: task, Priority: "B", Title: "Now"},
				{itemRef: event, Title: "Party", Details: "@bar", Names: []string{"@bar"}, When: "23:30 – Dec 22 01:00"},
			}},
			{"Tomorrow · Tue, Dec 22", []itemRow{{itemRef: moved, Title: "Moved", When: "14:00"}}},
			{"Mon, Dec 28", []itemRow{{itemRef: sync, Title: "Sync", Facts: []planner.Fact{{Kind: planner.FactRepeats, Text: "every mon"}}, When: "10:30–11:00"}}},
			{"Tue, Jan 19", []itemRow{{
				itemRef: event, Title: "Last day", Details: "+End", Names: []string{"+End"}, When: "All day",
				Facts: []planner.Fact{{Kind: planner.FactStatus, Text: "tentative"}, {Kind: planner.FactLocation, Text: "Here"}},
			}}},
			{"Tue, Jun 1", []itemRow{{itemRef: task, Title: "Far"}}},
			{"No date · 1", []itemRow{{itemRef: task, Title: "No date"}}},
		}
		if !reflect.DeepEqual(p.Groups, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", zone, p.Groups, want)
		}
		// Those of completed tasks would pile up.
		if want := []string{"+End", "+House", "@bar"}; !slices.Equal(p.Names, want) {
			t.Errorf("%s: got names %q, want %q", zone, p.Names, want)
		}
		done := itemRef{Kind: "tasks", Done: true}
		if want := []itemRow{
			{itemRef: done, Title: "Newer", Details: "+Old", Names: []string{"+Old"}, When: "Done Dec 2", Struck: true},
			{itemRef: done, Title: "Older", When: "Done Dec 1", Struck: true},
		}; !reflect.DeepEqual(p.Done, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", zone, p.Done, want)
		}
	}

	// Events with a time zone are shown in the browser's.
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	var p listPage
	if err := p.fill("2026-12-21 14:00-14:30 Over tz:Europe/Paris\n2026-12-22 01:00 Call tz:Europe/Paris", "", time.Date(2026, 12, 21, 9, 0, 0, 0, loc), planner.Clock24, ""); err != nil {
		t.Fatal(err)
	}
	want := []itemGroup{{"Today · Mon, Dec 21", []itemRow{
		{itemRef: itemRef{Kind: "events"}, Title: "Over", When: "08:00–08:30", Struck: true},
		{itemRef: itemRef{Kind: "events"}, Title: "Call", When: "19:00"},
	}}}
	if !reflect.DeepEqual(p.Groups, want) {
		t.Errorf("got %+v, want %+v", p.Groups, want)
	}
}

func TestListFillByPriority(t *testing.T) {
	events := strings.Join([]string{
		"2026-12-19..2026-12-23 Trip",
		"2026-12-21 23:30 Party @bar",
		"2026-12-28 Holiday",
	}, "\n")
	tasks := strings.Join([]string{
		"No date",
		"(B) Now due:2026-12-21",
		"(A) Undated",
		"(A) Overdue due:2026-12-20",
		"Far due:2027-06-01",
		"x 2026-12-02 Done",
	}, "\n")
	p := listPage{Sort: preferenceRow{Value: sortByPriority}}
	if err := p.fill(events, tasks, time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC), planner.Clock24, ""); err != nil {
		t.Fatal(err)
	}
	event, task := itemRef{Kind: "events"}, itemRef{Kind: "tasks"}
	want := []itemGroup{
		{"Priority A · 2", []itemRow{
			{itemRef: task, Priority: "A", Title: "Overdue", When: "Late · Dec 20", Late: true},
			{itemRef: task, Priority: "A", Title: "Undated"},
		}},
		{"Priority B · 1", []itemRow{{itemRef: task, Priority: "B", Title: "Now", When: "Today"}}},
		{"No priority · 2", []itemRow{
			{itemRef: task, Title: "Far", When: "Jun 1, 2027"},
			{itemRef: task, Title: "No date"},
		}},
		{"Events · 3", []itemRow{
			{itemRef: event, Title: "Trip", When: "Today · Until Dec 23"},
			{itemRef: event, Title: "Party", Details: "@bar", Names: []string{"@bar"}, When: "Today · 23:30"},
			{itemRef: event, Title: "Holiday", When: "Mon, Dec 28 · All day"},
		}},
	}
	if !reflect.DeepEqual(p.Groups, want) {
		t.Errorf("got  %+v\nwant %+v", p.Groups, want)
	}
	if len(p.Done) != 1 || p.Done[0].When != "Done Dec 2" {
		t.Errorf("got done %+v", p.Done)
	}
}
