package server

import (
	"errors"
	"net/http"
	neturl "net/url"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

func TestChangeTasks(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list := "/spaces/" + spaces[0].ID
	path := list + "/tasks"
	provider := client.Provider(spaces[0].ID, planner.KindTasks)
	// only returns the only task, as a computer would get it.
	only := func() syncer.Item {
		t.Helper()
		changes, err := provider.Changes(t.Context(), "")
		if err != nil || len(changes.Items) != 1 {
			t.Fatalf("got %+v, %v", changes, err)
		}
		return changes.Items[0]
	}
	today := planner.FormatDate(planner.DateOf(time.Now()))
	wantText := func(want string) syncer.Item {
		t.Helper()
		item := only()
		if want += " id:" + item.ID; item.Text != want {
			t.Errorf("got  %s\nwant %s", item.Text, want)
		}
		return item
	}

	// What the user wrote is kept if there's something wrong with it.
	for _, fields := range [][]string{
		{"text", " "},
		{"text", "Call <Mom>", "priority", "1"},
		{"text", "Call <Mom>", "due", "soon"},
		{"text", strings.Repeat("long ", maxText/5)},
	} {
		res := post(t, b, path, fields...)
		if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, `action="`+path+`"`) ||
			strings.Contains(fields[1], "Mom") && !strings.Contains(res.Body, `value="Call &lt;Mom&gt;"`) {
			t.Errorf("adding %.40q: got %d %.2000s", fields, res.Status, res.Body)
		}
	}

	res := post(t, b, path, "text", "Call\r\nMom  @phone id:mine", "priority", "b", "due", "2027-01-05")
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Path, list+"?saved=") || !strings.Contains(res.Body, "Call Mom") {
		t.Errorf("got %+v", res)
	}
	item := only()
	if want := "(B) " + today + " Call Mom @phone id:" + item.ID + " due:2027-01-05"; item.Text != want || item.ID == "mine" {
		t.Errorf("got  %s\nwant %s", item.Text, want)
	}

	edit := path + "/edit"
	editPage := edit + "?" + neturl.Values{"id": {item.ID}}.Encode()
	res = get(t, b, editPage)
	for _, want := range []string{`value="Call Mom @phone"`, `value="B"`, `value="2027-01-05"`, item.Revision} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("%s isn't on the page: %+v", want, res)
		}
	}
	if res := get(t, b, edit); res.Path != list {
		t.Errorf("editing nothing: got %s", res.Path)
	}
	for _, text := range []string{"", "x Call Dad", "(A) Call Dad"} {
		if res := post(t, b, edit, "id", item.ID, "revision", item.Revision, "text", text); res.Status != http.StatusBadRequest {
			t.Errorf("changing the text to %q: got %+v", text, res)
		}
	}
	res = post(t, b, edit, "id", item.ID, "revision", item.Revision, "text", "Call Dad +Family", "priority", "", "due", "")
	if res.Status != http.StatusOK || res.Path != list+"?saved="+item.ID {
		t.Errorf("got %+v", res)
	}
	changed := wantText(today + " Call Dad +Family")

	// The page was open since before the last change.
	res = post(t, b, edit, "id", item.ID, "revision", item.Revision, "text", "Call Grandma")
	if res.Status != http.StatusConflict || !strings.Contains(res.Body, "Call Dad") || !strings.Contains(res.Body, `value="Call Grandma"`) ||
		!strings.Contains(res.Body, changed.Revision) {
		t.Errorf("got %+v", res)
	}
	wantText(today + " Call Dad +Family")

	for _, step := range []struct{ done, want string }{
		{"true", "x " + today + " " + today + " Call Dad +Family"},
		{"false", today + " Call Dad +Family"},
	} {
		if res := post(t, b, path+"/done", "id", item.ID, "done", step.done); res.Status != http.StatusOK || res.Path != list {
			t.Errorf("got %+v", res)
		}
		first := wantText(step.want)
		post(t, b, path+"/done", "id", item.ID, "done", step.done)
		if again := only(); again.Revision != first.Revision {
			t.Error("doing it twice made another revision")
		}
	}

	// Others can't change anything, and neither can other sites.
	before := only()
	allowMore(s)
	other := signedUp(t, url)
	for _, p := range []string{path, edit, path + "/done", path + "/delete"} {
		fields := []string{"id", before.ID, "revision", before.Revision, "text", "Stolen", "done", "true"}
		if res := post(t, other, p, fields...); res.Status != http.StatusNotFound {
			t.Errorf("%s as another user: got %+v", p, res)
		}
		if res := post(t, newBrowser(t, url), p, fields...); res.Status != http.StatusUnauthorized {
			t.Errorf("%s when signed out: got %+v", p, res)
		}
	}
	if res := get(t, other, editPage); res.Status != http.StatusNotFound || strings.Contains(res.Body, "Dad") {
		t.Errorf("the edit page as another user: got %+v", res)
	}
	if after := only(); after != before {
		t.Errorf("got %+v, want %+v", after, before)
	}

	// What's deleted has to be what the user saw.
	if res := post(t, b, path+"/delete", "id", before.ID, "revision", item.Revision); res.Status != http.StatusConflict {
		t.Errorf("deleting an older revision: got %+v", res)
	}
	only()
	if res := post(t, b, path+"/delete", "id", before.ID, "revision", before.Revision); res.Status != http.StatusOK || res.Path != list {
		t.Errorf("deleting: got %+v", res)
	}
	if changes, err := provider.Changes(t.Context(), ""); err != nil || len(changes.Items) != 0 {
		t.Errorf("after deleting: got %+v, %v", changes, err)
	}

	// An edit must not bring back a task that was deleted.
	for _, revision := range []string{"", before.Revision} {
		if res := post(t, b, edit, "id", before.ID, "revision", revision, "text", "Back"); res.Status != http.StatusNotFound {
			t.Errorf("editing a deleted task: got %+v", res)
		}
	}
}

func TestCreateItemTakenID(t *testing.T) {
	var ids []string
	err := createItem(func(id string) error {
		ids = append(ids, id)
		if len(ids) == 1 {
			return syncer.ErrConflict
		}
		return nil
	})
	if err != nil || len(ids) != 2 || ids[0] == ids[1] {
		t.Errorf("got %v after trying %q", err, ids)
	}

	failed := errors.New("failed")
	for _, want := range []error{syncer.ErrConflict, failed} {
		if err := createItem(func(string) error { return want }); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}
