package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

var defaultPreferences = calendarPreferences{time.Monday, planner.Clock24}

func TestSetPreferences(t *testing.T) {
	_, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID
	text := planner.FormatDate(planner.Today()) + " 13:30-14:00 Sync every:day id:a"
	if _, err := client.Provider(spaces[0].ID, planner.KindEvents).Put(t.Context(), syncer.Item{ID: "a", Text: text}); err != nil {
		t.Fatal(err)
	}
	wantIn := func(path string, wants ...string) {
		t.Helper()
		res := get(t, b, path)
		for _, want := range wants {
			if !strings.Contains(res.Body, want) {
				t.Errorf("%s doesn't have %q", path, want)
			}
		}
	}

	wantIn("/settings", `value="vivid" aria-pressed="true"`, `value="monday" aria-pressed="true"`, `value="24h" aria-pressed="true"`)
	wantIn(path, "13:30–14:00", `data-week-start="1"`)
	wantIn(path+"/calendar", "13:30–14:00", `<tr><th scope="col">Mon</th>`)

	if res := post(t, b, "/settings/preferences", "week-start", "friday"); res.Status != http.StatusBadRequest {
		t.Errorf("unknown choice: got %+v", res)
	}
	// Each is saved without changing the others.
	post(t, b, "/settings/preferences", "week-start", "sunday")
	wantIn("/settings", `value="sunday" aria-pressed="true"`, `value="24h" aria-pressed="true"`)
	if res := post(t, b, "/settings/preferences", "time-format", "12h"); res.Path != "/settings" {
		t.Errorf("choosing 12h: got %+v", res)
	}
	wantIn("/settings", `value="sunday" aria-pressed="true"`, `value="12h" aria-pressed="true"`)
	wantIn(path, "1:30–2:00 PM", `data-week-start="0"`)
	wantIn(path+"/calendar", "1:30–2:00 PM", `<tr><th scope="col">Sun</th>`)
	wantIn(path+"/dashboard", "1:30–2:00 PM", "<b>Sun</b>")

	// The list has its own buttons for how it's sorted, which go back to it.
	wantIn(path, `value="date" class="secondary" aria-pressed="true"`, "Today · ")
	if res := post(t, b, "/settings/preferences", "list-sort", "priority", "next", path); res.Path != path {
		t.Errorf("sorting by priority: got %+v", res)
	}
	wantIn(path, `value="priority" class="secondary" aria-pressed="true"`, "Events · 30")
	wantIn("/settings", `value="priority" aria-pressed="true"`)

	other, _ := signedUpAs(t, url, "bob")
	if res := get(t, other, "/settings"); !strings.Contains(res.Body, `value="monday" aria-pressed="true"`) {
		t.Errorf("another user: got %+v", res)
	}
}

// With weeks from Sunday, the dashboard still has the 7 days after a Saturday.
func TestDashboardFillFromSunday(t *testing.T) {
	now := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC) // a Saturday
	var p dashboardPage
	prefs := calendarPreferences{time.Sunday, planner.Clock12}
	if err := p.fill("2027-01-02 09:00 Last", "", now, prefs); err != nil {
		t.Fatal(err)
	}
	if p.Days[0].Date != "2026-12-20" || p.Weekdays[0] != "Sun" || p.Month.Weeks[0][0].Date != "2026-11-29" {
		t.Errorf("days from %s, weekdays %v, month from %s", p.Days[0].Date, p.Weekdays, p.Month.Weeks[0][0].Date)
	}
	if len(p.Soon) != 1 || p.Soon[0].Time != "9:00 AM" {
		t.Errorf("soon = %+v", p.Soon)
	}
}
