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

func TestCreateEvent(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list := "/spaces/" + spaces[0].ID
	// texts returns the events as a computer would get them, without their IDs.
	texts := func() []string {
		t.Helper()
		changes, err := client.Provider(spaces[0].ID, planner.KindEvents).Changes(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, item := range changes.Items {
			if item.ID == "mine" || !strings.Contains(item.Text, " id:"+item.ID) {
				t.Errorf("got ID %q for %s", item.ID, item.Text)
			}
			texts = append(texts, strings.Replace(item.Text, " id:"+item.ID, "", 1))
		}
		return texts
	}
	date := func(days int) string { return planner.FormatDate(planner.DateOf(time.Now().AddDate(0, 0, days))) }

	// What the user wrote is kept if there's something wrong with it.
	for _, test := range []struct{ want, line string }{
		{"empty", date(1)},
		{"ends before it starts", date(2) + ".." + date(1) + " Lunch <1>"},
		{"until: can&#39;t be before", date(2) + " Lunch <1> every:day until:" + date(1)},
		{"invalid status", date(2) + " Lunch <1> status:no"},
		{"loc: can&#39;t be empty", date(2) + " Lunch <1> loc:"},
		{"larger than", date(1) + strings.Repeat(" long", maxText/5)},
	} {
		res := post(t, b, list, "line", test.line)
		if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, test.want) || strings.Contains(res.Body, "calendartxt") || lineIn(t, res) != test.line {
			t.Errorf("adding %.60q: got %d %.3000s", test.line, res.Status, res.Body)
		}
	}
	if got := texts(); len(got) > 0 {
		t.Fatalf("saved %q", got)
	}

	res := post(t, b, list, "line", date(1)+" 12:00-13:00 Lunch\r\n+Friends id:mine loc:\"Room  1\" every:week until:"+date(100))
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Path, list+"?saved=") || !strings.Contains(res.Body, "12:00–13:00") || strings.Contains(res.Body, "Saved ") {
		t.Errorf("got %+v", res)
	}
	post(t, b, list, "line", date(2)+".."+date(4)+" Trip")
	post(t, b, list, "line", date(3)+" 22:00.."+date(4)+" 06:00 Night shift")
	res = post(t, b, list, "line", date(365)+" Dentist <3")
	if !strings.Contains(res.Body, "Saved Dentist &lt;3 on") {
		t.Errorf("no notice about an event that isn't shown: %+v", res)
	}
	want := map[string]bool{
		date(1) + ` 12:00-13:00 Lunch +Friends loc:"Room  1" every:week until:` + date(100): true,
		date(2) + ".." + date(4) + " Trip":                                                  true,
		date(3) + " 22:00.." + date(4) + " 06:00 Night shift":                               true,
		date(365) + " Dentist <3":                                                           true,
	}
	got := texts()
	if len(got) != len(want) {
		t.Errorf("got %q", got)
	}
	for _, text := range got {
		if !want[text] {
			t.Errorf("got event %s", text)
		}
	}

	// Others can't add anything.
	allowMore(s)
	spam := date(1) + " Spam"
	if res := post(t, signedUp(t, url), list, "line", spam); res.Status != http.StatusNotFound {
		t.Errorf("as another user: got %+v", res)
	}
	if res := post(t, newBrowser(t, url), list, "line", spam); res.Status != http.StatusUnauthorized {
		t.Errorf("when signed out: got %+v", res)
	}
	if after := texts(); len(after) != len(got) {
		t.Errorf("got %q", after)
	}
}

func TestChangeEvents(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list := "/spaces/" + spaces[0].ID
	edit := list + "/events/a%2Fb@c"
	provider := client.Provider(spaces[0].ID, planner.KindEvents)
	const series = `2030-01-07 10:00-11:00 Sync <1> +Work tz:Europe/Paris every:week count:5 url:https://example.com id:a/b@c
2030-01-15 14:00 Moved tz:Europe/Paris id:a/b@c replaces:2030-01-14`
	first, err := provider.Put(t.Context(), syncer.Item{ID: "a/b@c", Text: series})
	if err != nil {
		t.Fatal(err)
	}
	current := func() syncer.Item {
		t.Helper()
		changes, err := provider.Changes(t.Context(), "")
		if err != nil || len(changes.Items) != 1 {
			t.Fatalf("got %+v, %v", changes, err)
		}
		return changes.Items[0]
	}

	res := get(t, b, edit)
	shown, _, _ := strings.Cut(series, " id:")
	if got := lineIn(t, res); got != shown || !strings.Contains(res.Body, "all its repeats") || !strings.Contains(res.Body, first.Revision) {
		t.Errorf("got line %q, want %q: %+v", got, shown, res)
	}
	res = get(t, b, edit+"?replaces=2030-01-14")
	if got, want := lineIn(t, res), "2030-01-15 14:00 Moved tz:Europe/Paris replaces:2030-01-14"; got != want || strings.Contains(res.Body, `data-field="every"`) {
		t.Errorf("the page of one that was moved: got line %q, want %q: %+v", got, want, res)
	}
	if want := `action="` + edit + `?replaces=2030-01-14"`; !strings.Contains(res.Body, want) {
		t.Errorf("the page of one that was moved: missing %s", want)
	}
	if res := get(t, b, edit+"?replaces=2030-01-21"); res.Status != http.StatusNotFound {
		t.Errorf("one that wasn't moved: got %+v", res)
	}

	fields := func(revision, line string) []string {
		return []string{"revision", revision, "line", line}
	}
	res = post(t, b, edit, fields(first.Revision, "2030-01-07 10:00 Sync every:week until:2030-01-01")...)
	if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "all its repeats") {
		t.Errorf("repeating until before it starts: got %+v", res)
	}
	// It stays an event, and the same one.
	for _, line := range []string{"Sync", "2030-01-07 Sync replaces:2030-01-14"} {
		if res := post(t, b, edit, fields(first.Revision, line)...); res.Status != http.StatusBadRequest {
			t.Errorf("changing it to %q: got %+v", line, res)
		}
	}
	res = post(t, b, edit, fields(first.Revision, "2030-01-07 10:30-11:00 Standup +Work tz:Europe/Paris every:week")...)
	if res.Status != http.StatusOK || res.Path != list+"?saved=a%2Fb%40c" {
		t.Errorf("got %+v", res)
	}
	changed := current()
	for _, want := range []string{"2030-01-07 10:30-11:00", "Standup", "tz:Europe/Paris", "every:week", " id:a/b@c\n2030-01-15 14:00 Moved"} {
		if !strings.Contains(changed.Text, want) {
			t.Errorf("%q isn't in %s", want, changed.Text)
		}
	}
	res = post(t, b, edit, fields(first.Revision, "2030-01-07 Mine")...)
	if res.Status != http.StatusConflict || !strings.Contains(res.Body, "Standup") || lineIn(t, res) != "2030-01-07 Mine" || !strings.Contains(res.Body, changed.Revision) {
		t.Errorf("changing an older revision: got %+v", res)
	}

	allowMore(s)
	other := signedUp(t, url)
	for _, p := range []string{edit, edit + "/delete"} {
		if res := post(t, other, p, fields(changed.Revision, "2030-01-07 Stolen")...); res.Status != http.StatusNotFound {
			t.Errorf("%s as another user: got %+v", p, res)
		}
	}

	// Without the one that was moved, the series must not have it on its old date.
	if res := post(t, b, edit+"/delete", "replaces", "2030-01-14", "revision", first.Revision); res.Status != http.StatusConflict {
		t.Errorf("deleting an older revision: got %+v", res)
	}
	post(t, b, edit+"/delete", "replaces", "2030-01-14", "revision", changed.Revision)
	left := current()
	if strings.Contains(left.Text, "Moved") || !strings.Contains(left.Text, "except:2030-01-14") {
		t.Errorf("got %s", left.Text)
	}
	post(t, b, edit+"/delete", "revision", left.Revision)
	if changes, err := provider.Changes(t.Context(), ""); err != nil || len(changes.Items) != 0 {
		t.Errorf("after deleting: got %+v, %v", changes, err)
	}
}
