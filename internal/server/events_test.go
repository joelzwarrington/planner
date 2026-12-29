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
	path := list + "/events"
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

	if res := get(t, b, path); !strings.Contains(res.Body, `action="`+path+`"`) || !strings.Contains(res.Body, `value="`+date(0)+`"`) {
		t.Errorf("the form isn't there: %+v", res)
	}

	// What the user wrote is kept if there's something wrong with it.
	for _, test := range []struct {
		want   string
		fields []string
	}{
		{"Check the text", []string{"text", " ", "date", date(1)}},
		{"Check the date", []string{"text", "Lunch <1>"}},
		{"Check the start", []string{"text", "Lunch <1>", "date", "soon"}},
		{"Check the start", []string{"text", "Lunch <1>", "date", date(1), "end", "12:00"}},
		{"Check the end", []string{"text", "Lunch <1>", "date", date(1), "start", "12:00", "enddate", date(2)}},
		{"ends before it starts", []string{"text", "Lunch <1>", "date", date(2), "enddate", date(1)}},
		{"Check the until", []string{"text", "Lunch <1>", "date", date(2), "every", "day", "until", date(1)}},
		{"invalid status", []string{"text", "Lunch <1> status:no", "date", date(2)}},
		{"larger than", []string{"text", strings.Repeat("long ", maxText/5), "date", date(1)}},
	} {
		res := post(t, b, path, test.fields...)
		if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, test.want) || strings.Contains(res.Body, "calendartxt") ||
			strings.Contains(test.fields[1], "Lunch") && !strings.Contains(res.Body, `value="Lunch &lt;1&gt;`) {
			t.Errorf("adding %.60q: got %d %.3000s", test.fields, res.Status, res.Body)
		}
	}
	if got := texts(); len(got) > 0 {
		t.Fatalf("saved %q", got)
	}

	res := post(t, b, path, "text", "Lunch\r\n+Friends  id:mine", "date", date(1), "start", "12:00", "end", "13:00",
		"location", "Room 1", "every", "week", "until", date(100))
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Path, list+"?saved=") || !strings.Contains(res.Body, "12:00–13:00") || strings.Contains(res.Body, `role="status"`) {
		t.Errorf("got %+v", res)
	}
	post(t, b, path, "text", "Trip", "date", date(2), "enddate", date(4))
	post(t, b, path, "text", "Night shift", "date", date(3), "start", "22:00", "end", "06:00", "enddate", date(4))
	res = post(t, b, path, "text", "Dentist <3", "date", date(365))
	if !strings.Contains(res.Body, "Saved Dentist &lt;3 on") {
		t.Errorf("no notice about an event that isn't shown: %+v", res)
	}
	want := map[string]bool{
		date(1) + ` 12:00-13:00 Lunch +Friends loc:"Room 1" every:week until:` + date(100): true,
		date(2) + ".." + date(4) + " Trip":                                                 true,
		date(3) + " 22:00.." + date(4) + " 06:00 Night shift":                              true,
		date(365) + " Dentist <3":                                                          true,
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
	fields := []string{"text", "Spam", "date", date(1)}
	if res := post(t, signedUp(t, url), path, fields...); res.Status != http.StatusNotFound {
		t.Errorf("as another user: got %+v", res)
	}
	if res := post(t, newBrowser(t, url), path, fields...); res.Status != http.StatusUnauthorized {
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
	path := list + "/events"
	provider := client.Provider(spaces[0].ID, planner.KindEvents)
	const series = `2030-01-07 10:00-11:00 Sync <1> +Work tz:Europe/Paris every:week count:5 url:https://example.com id:a@b
2030-01-15 14:00 Moved tz:Europe/Paris id:a@b replaces:2030-01-14`
	first, err := provider.Put(t.Context(), syncer.Item{ID: "a@b", Text: series})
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

	edit := path + "/edit"
	res := get(t, b, edit+"?id=a%40b")
	for _, want := range []string{`value="Sync &lt;1&gt; &#43;Work"`, `value="2030-01-07"`, `value="10:00"`, `value="11:00"`, `value="week" selected`, "Europe/Paris", "all of its repeats", first.Revision} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("%s isn't on the page: %+v", want, res)
		}
	}
	if res := get(t, b, edit+"?id=a%40b&replaces=2030-01-14"); !strings.Contains(res.Body, `value="Moved"`) {
		t.Errorf("the page of one that was moved: got %+v", res)
	}
	if res := get(t, b, edit+"?id=a%40b&replaces=2030-01-21"); res.Status != http.StatusNotFound {
		t.Errorf("one that wasn't moved: got %+v", res)
	}

	fields := func(revision, text string, more ...string) []string {
		return append([]string{"id", "a@b", "revision", revision, "text", text, "date", "2030-01-07"}, more...)
	}
	res = post(t, b, edit, fields(first.Revision, "Sync", "start", "10:00", "every", "week", "until", "2030-01-01")...)
	if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "all of its repeats") {
		t.Errorf("repeating until before it starts: got %+v", res)
	}
	// What the form doesn't have is kept.
	res = post(t, b, edit, fields(first.Revision, "Standup +Work", "start", "10:30", "end", "11:00", "every", "week")...)
	if res.Status != http.StatusOK || res.Path != list+"?saved=a%40b" {
		t.Errorf("got %+v", res)
	}
	changed := current()
	for _, want := range []string{"2030-01-07 10:30-11:00", "Standup", "tz:Europe/Paris", "every:week", "count:5", "url:https://example.com", "\n2030-01-15 14:00 Moved"} {
		if !strings.Contains(changed.Text, want) {
			t.Errorf("%q isn't in %s", want, changed.Text)
		}
	}
	res = post(t, b, edit, fields(first.Revision, "Mine", "start", "10:00")...)
	if res.Status != http.StatusConflict || !strings.Contains(res.Body, "Standup") || !strings.Contains(res.Body, `value="Mine"`) || !strings.Contains(res.Body, changed.Revision) {
		t.Errorf("changing an older revision: got %+v", res)
	}

	allowMore(s)
	other := signedUp(t, url)
	for _, p := range []string{edit, path + "/delete"} {
		if res := post(t, other, p, fields(changed.Revision, "Stolen")...); res.Status != http.StatusNotFound {
			t.Errorf("%s as another user: got %+v", p, res)
		}
	}

	// Without the one that was moved, the series must not have it on its old date.
	if res := post(t, b, path+"/delete", "id", "a@b", "replaces", "2030-01-14", "revision", first.Revision); res.Status != http.StatusConflict {
		t.Errorf("deleting an older revision: got %+v", res)
	}
	post(t, b, path+"/delete", "id", "a@b", "replaces", "2030-01-14", "revision", changed.Revision)
	left := current()
	if strings.Contains(left.Text, "Moved") || !strings.Contains(left.Text, "except:2030-01-14") {
		t.Errorf("got %s", left.Text)
	}
	post(t, b, path+"/delete", "id", "a@b", "revision", left.Revision)
	if changes, err := provider.Changes(t.Context(), ""); err != nil || len(changes.Items) != 0 {
		t.Errorf("after deleting: got %+v, %v", changes, err)
	}
}
