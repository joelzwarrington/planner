package server

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

func TestDashboardFill(t *testing.T) {
	events := strings.Join([]string{
		"2026-12-23 10:30-11:00 Sync every:week",
		"2026-12-23 Holiday",
		"2026-12-31 Too late",
	}, "\n")
	tasks := strings.Join([]string{
		"(B) Later late due:2026-12-20",
		"(A) Late due:2026-12-01",
		"Due today due:2026-12-23",
		"x 2026-12-22 Done today due:2026-12-23",
		"x 2026-12-20 Done last week",
		"(A) Soon due:2026-12-25",
		"No date",
	}, "\n")
	loc, err := time.LoadLocation("America/Edmonton")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, loc) // a Wednesday
	p := dashboardPage{Space: api.Space{ID: "s"}}
	if err := p.fill(events, tasks, now, defaultPreferences); err != nil {
		t.Fatal(err)
	}

	if p.Date != "Wednesday, December 23" || p.Range != "Dec 21 – Jan 3" || p.Summary != "5 open · 2 overdue" {
		t.Errorf("got date %q, range %q, summary %q", p.Date, p.Range, p.Summary)
	}
	if len(p.Days) != 14 || p.Days[0].Date != "2026-12-21" || !p.Days[2].Today {
		t.Errorf("days from %s, %d of them", p.Days[0].Date, len(p.Days))
	}
	if p.Month.Month != "December 2026" || p.DoneThisWeek != 1 || p.PriorityA != 2 {
		t.Errorf("got month %q, %d done this week, %d with priority A", p.Month.Month, p.DoneThisWeek, p.PriorityA)
	}
	if len(p.Tasks) != 3 || p.Tasks[0].Title != "Priority A" {
		t.Errorf("got task groups %+v", p.Tasks)
	}

	when := func(rows []agendaRow) (got []string) {
		for _, r := range rows {
			got = append(got, r.When+" "+r.Title)
		}
		return got
	}
	if got, want := when(p.Now), []string{"Dec 1 Late", "Dec 20 Later late", "All day Holiday", "Today Due today", "10:30–11:00 Sync"}; !reflect.DeepEqual(got, want) {
		t.Errorf("now = %q, want %q", got, want)
	}
	if got, want := when(p.Soon), []string{"Fri 25 Soon", "Wed 30 Sync"}; !reflect.DeepEqual(got, want) {
		t.Errorf("soon = %q, want %q", got, want)
	}
}

func TestDashboardTasks(t *testing.T) {
	now := time.Date(2026, 12, 21, 23, 0, 0, 0, time.FixedZone("", -7*3600))
	_, tasks, err := parseItems("", strings.Join([]string{
		"No date",
		"(B) Later due:2027-02-01",
		"(B) Tomorrow due:2026-12-22 @home +House",
		"(B) Whenever",
		"(A) Overdue due:2026-12-20",
		"(A) Now due:2026-12-21",
		"x 2026-12-02 Done",
	}, "\n"), now.Location())
	if err != nil {
		t.Fatal(err)
	}
	var p dashboardPage
	p.addTasks(tasks, now)
	want := dashboardPage{
		Summary: "6 open · 1 overdue",
		Tasks: []itemGroup{
			{"Priority A", []itemRow{
				{Priority: "A", Title: "Overdue", When: "Late · Dec 20", Late: true},
				{Priority: "A", Title: "Now", When: "Today"},
			}},
			{"Priority B", []itemRow{
				{Priority: "B", Title: "Tomorrow", Details: "+House @home", Names: []string{"+House", "@home"}, When: "Tue, Dec 22"},
				{Priority: "B", Title: "Later", When: "Feb 1, 2027"},
				{Priority: "B", Title: "Whenever"},
			}},
			{"No priority", []itemRow{{Title: "No date"}}},
		},
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got  %+v\nwant %+v", p, want)
	}
}

func TestDashboardPage(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID + "/dashboard"
	today := planner.FormatDate(planner.Today())
	if _, err := client.Provider(spaces[0].ID, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "(A) <b>Task due:" + today + " id:a"}); err != nil {
		t.Fatal(err)
	}
	res := get(t, b, path+"?interval=1")
	if res.Status != http.StatusOK {
		t.Fatalf("got %+v", res)
	}
	for _, want := range []string{"&lt;b&gt;Task", `data-interval="5"`, `class="progress"`, "/static/swipe.js", "/static/dashboard.js", `<a class="exit" href="/spaces/` + spaces[0].ID + `"`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the dashboard doesn't have %q", want)
		}
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("got policy %q", csp)
	}
	if res := get(t, b, path+"?interval=soon"); !strings.Contains(res.Body, `data-interval="15"`) {
		t.Errorf("an invalid interval: got %+v", res)
	}

	allowMore(s)
	if res := get(t, signedUp(t, url), path); res.Status != http.StatusNotFound {
		t.Errorf("as another user: got %+v", res)
	}
	if res := get(t, newBrowser(t, url), path); !strings.HasPrefix(res.Path, "/login?next=%2Fspaces%2F") {
		t.Errorf("when signed out: got %s", res.Path)
	}
}
