package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
)

func TestCreateEvent(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID + "/events"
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

	if res := get(t, b, path); !strings.Contains(res.Body, `action="events"`) || !strings.Contains(res.Body, `value="`+date(0)+`"`) {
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
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Path, path+"?added=") || !strings.Contains(res.Body, "12:00–13:00") || strings.Contains(res.Body, `role="status"`) {
		t.Errorf("got %+v", res)
	}
	post(t, b, path, "text", "Trip", "date", date(2), "enddate", date(4))
	post(t, b, path, "text", "Night shift", "date", date(3), "start", "22:00", "end", "06:00", "enddate", date(4))
	res = post(t, b, path, "text", "Dentist <3", "date", date(365))
	if !strings.Contains(res.Body, "Added Dentist &lt;3 on") {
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
