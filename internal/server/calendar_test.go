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

func TestCalendarFill(t *testing.T) {
	events := strings.Join([]string{
		"2026-11-30 Outside the month",
		"2026-12-21 10:30-11:00 Sync every:week until:2026-12-28",
		"2026-12-24..2026-12-26 Trip +Family",
		"2026-12-22 23:00..2026-12-24 01:00 Party @bar",
		"2026-12-21 Holiday",
		"2026-12-29 09:00 Cancelled status:cancelled",
		"2027-01-04 Next month",
		"2027-01-05 Too late",
	}, "\n")
	tasks := strings.Join([]string{
		"(A) Overdue due:2026-12-20 id:a",
		"Due today due:2026-12-21",
		"x 2026-12-21 Done due:2026-12-23",
		"No date",
		"x Done without a date",
	}, "\n")
	for _, zone := range []string{"America/Edmonton", "Pacific/Auckland"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 21, 23, 0, 0, 0, loc)
		p := calendarPage{Space: api.Space{ID: "s"}}
		if err := p.fill(events, tasks, now, now, defaultPreferences); err != nil {
			t.Fatal(err)
		}

		if p.Month != "December 2026" || p.Prev != "2026-11" || p.Next != "2027-01" || !p.ThisMonth {
			t.Errorf("%s: got month %q, %q to %q, this month %v", zone, p.Month, p.Prev, p.Next, p.ThisMonth)
		}
		if p.Undated != 1 {
			t.Errorf("%s: undated = %d, want 1", zone, p.Undated)
		}
		if want := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}; !reflect.DeepEqual(p.Weekdays, want) {
			t.Errorf("%s: weekdays = %v", zone, p.Weekdays)
		}
		// Nov 30 to Jan 3.
		if len(p.Weeks) != 5 || p.Weeks[0][0].Date != "2026-11-30" || p.Weeks[4][6].Date != "2027-01-03" {
			t.Fatalf("%s: weeks from %s, %d of them", zone, p.Weeks[0][0].Date, len(p.Weeks))
		}

		got := make(map[string][]calendarItem)
		for _, week := range p.Weeks {
			for _, d := range week {
				if d.Today != (d.Date == "2026-12-21") {
					t.Errorf("%s: %s today = %v", zone, d.Date, d.Today)
				}
				if d.Outside != (d.Date < "2026-12-01" || d.Date > "2026-12-31") {
					t.Errorf("%s: %s outside = %v", zone, d.Date, d.Outside)
				}
				for _, item := range d.Items {
					if item.ID == "" {
						item.itemRef = itemRef{}
					}
					got[d.Date] = append(got[d.Date], item)
				}
			}
		}
		want := map[string][]calendarItem{
			"2026-11-30": {{Title: "Outside the month", Struck: true}},
			"2026-12-20": {{itemRef: itemRef{Kind: "tasks", ID: "a", Path: "/spaces/s/tasks/a", Href: "/spaces/s/tasks/a"}, Task: true, Priority: "A", Title: "Overdue", Late: true}},
			"2026-12-21": {
				{Title: "Holiday"},
				{Task: true, Title: "Due today"},
				{Time: "10:30–11:00", Title: "Sync", Struck: true},
			},
			"2026-12-22": {{Time: "23:00", Title: "Party", Details: "@bar"}},
			"2026-12-23": {{Title: "Party", Details: "@bar"}, {Task: true, Title: "Done", Struck: true}},
			"2026-12-24": {{Time: "until 01:00", Title: "Party", Details: "@bar"}, {Title: "Trip", Details: "+Family"}},
			"2026-12-25": {{Title: "Trip", Details: "+Family"}},
			"2026-12-26": {{Title: "Trip", Details: "+Family"}},
			"2026-12-28": {{Time: "10:30–11:00", Title: "Sync"}},
			"2026-12-29": {{Time: "09:00", Title: "Cancelled", Details: "cancelled", Struck: true}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", zone, got, want)
		}
	}
}

func TestCalendarPage(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID + "/calendar"
	today := planner.FormatDate(planner.Today())
	for kind, text := range map[string]string{
		planner.KindTasks:  "(A) <b>Task due:" + today + " id:a",
		planner.KindEvents: today + " <b>Event every:day id:a",
	} {
		if _, err := client.Provider(spaces[0].ID, kind).Put(t.Context(), syncer.Item{ID: "a", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	res := get(t, b, path)
	if res.Status != http.StatusOK {
		t.Fatalf("got %+v", res)
	}
	for _, want := range []string{"&lt;b&gt;Task", "&lt;b&gt;Event", `aria-current="date"`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the calendar doesn't have %q", want)
		}
	}
	if res := get(t, b, path+"?month=2030-02"); res.Status != http.StatusOK || !strings.Contains(res.Body, "February 2030") || strings.Contains(res.Body, `aria-current="date"`) {
		t.Errorf("another month: got %+v", res)
	}
	// Weeks start on Monday, and November on a Sunday, so its first week is mostly October.
	if _, err := client.Provider(spaces[0].ID, planner.KindEvents).Put(t.Context(), syncer.Item{ID: "b", Text: "2026-10-31 Before id:b"}); err != nil {
		t.Fatal(err)
	}
	res = get(t, b, path+"?month=2026-11")
	for _, want := range []string{`href="#day-2026-10-31"`, `<section id="day-2026-10-31" class="outside">`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("phones don't have the days outside the month: missing %s", want)
		}
	}
	if res := get(t, b, path+"?month=soon"); res.Status != http.StatusBadRequest {
		t.Errorf("an invalid month: got %+v", res)
	}

	allowMore(s)
	if res := get(t, signedUp(t, url), path); res.Status != http.StatusNotFound || strings.Contains(res.Body, "Task") {
		t.Errorf("as another user: got %+v", res)
	}
	if res := get(t, newBrowser(t, url), path); !strings.HasPrefix(res.Path, "/login?next=%2Fspaces%2F") {
		t.Errorf("when signed out: got %s", res.Path)
	}
}
