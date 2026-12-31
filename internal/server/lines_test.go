package server

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server/servertest"
	"joelw.dev/planner/internal/syncer"
)

var lineInput = regexp.MustCompile(`(?s)<textarea name="line"[^>]*>(.*?)</textarea>`)

// lineIn returns the line in the form of a page.
func lineIn(t *testing.T, res servertest.Response) string {
	t.Helper()
	match := lineInput.FindStringSubmatch(res.Body)
	if match == nil {
		t.Fatalf("there's no form: %+v", res)
	}
	return html.UnescapeString(match[1])
}

func TestHelpWithLine(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	client := api.NewClient(url, login(t, url, b))
	spaces, err := client.Spaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Provider(spaces[0].ID, planner.KindTasks).Put(t.Context(), syncer.Item{ID: "a", Text: "Clean +Home id:a"}); err != nil {
		t.Fatal(err)
	}
	path := "/spaces/" + spaces[0].ID + "/line"
	ask := func(req lineRequest) lineResponse {
		t.Helper()
		res, err := b.Do(t.Context(), "POST", path, req)
		if err != nil {
			t.Fatal(err)
		}
		var help lineResponse
		if err := json.Unmarshal([]byte(res.Body), &help); err != nil || res.Status != http.StatusOK {
			t.Fatalf("%+v: got %+v, %v", req, res, err)
		}
		return help
	}
	names := func(p *linePicker) []string {
		if p == nil {
			return nil
		}
		var names []string
		for _, c := range p.Choices {
			names = append(names, c.Name)
		}
		return names
	}

	// The emoji is one character, but two units in scripts.
	got := ask(lineRequest{Line: "(A) 😀 +ho", Cursor: 10})
	if want := []linePart{{"priority", 0, 3}, {"project", 7, 10}}; !slices.Equal(got.Parts, want) || got.Word != 7 || got.Event {
		t.Errorf("got %+v, want parts %v", got, want)
	}
	if p := got.Picker; !slices.Equal(names(p), []string{"Home"}) || p.Start != 8 || p.End != 10 || p.Menu || p.Dates {
		t.Errorf("got picker %+v", p)
	}
	home := "Home"
	if got := ask(lineRequest{Line: "(A) 😀 +ho", Cursor: 10, Set: &home}); got.Line != "(A) 😀 +Home " || got.Cursor != 13 || got.Picker != nil {
		t.Errorf("choosing a project: got %+v", got)
	}

	if got := ask(lineRequest{Line: "Call /du", Cursor: 8}); got.Picker == nil || !got.Picker.Menu || names(got.Picker)[0] != "Due date" {
		t.Errorf("searching the menu: got %+v", got)
	}
	got = ask(lineRequest{Line: "Call /du", Cursor: 8, Add: "due", Menu: true})
	if got.Line != "Call due:" || got.Cursor != 9 || got.Picker == nil || !got.Picker.Dates || !got.Invalid || !got.Empty {
		t.Errorf("adding from the menu: got %+v", got)
	}
	if got := ask(lineRequest{Line: "Call", Cursor: 4, Add: "+"}); got.Line != "Call +" || !slices.Equal(names(got.Picker), []string{"Home"}) {
		t.Errorf("adding a project: got %+v", got)
	}

	// Adding a date makes it an event, which has other fields.
	hasEvery := func(res lineResponse) bool {
		return slices.ContainsFunc(res.Fields, func(f lineField) bool { return f.Key == "every" })
	}
	if got := ask(lineRequest{Line: "Call", Cursor: 4, Add: planner.KeyStart}); !got.Event || !hasEvery(got) || !strings.Contains(got.Line, " Call") {
		t.Errorf("adding a date: got %+v", got)
	}
	if got := ask(lineRequest{Line: "2030-01-15 Moved", Kind: planner.KindEvents, Replaces: "2030-01-14"}); !got.Event || hasEvery(got) {
		t.Errorf("an occurrence: got %+v", got)
	}
	if got := ask(lineRequest{Line: "Call due:soon", Cursor: 99}); !got.Invalid || got.Empty || !strings.Contains(got.Summary, "due") || got.Cursor != 13 {
		t.Errorf("an invalid date: got %+v", got)
	}
	if got := ask(lineRequest{Cursor: -1}); !got.Empty || got.Word != -1 {
		t.Errorf("nothing: got %+v", got)
	}

	for _, req := range []lineRequest{{Line: "Call", Cursor: 4, Set: &home}, {Line: "Call", Cursor: 4, Add: "every"}} {
		if res, err := b.Do(t.Context(), "POST", path, req); err != nil || res.Status != http.StatusBadRequest {
			t.Errorf("%+v: got %+v, %v", req, res, err)
		}
	}
	allowMore(s)
	for want, other := range map[int]*servertest.Browser{http.StatusNotFound: signedUp(t, url), http.StatusUnauthorized: newBrowser(t, url)} {
		if res, err := other.Do(t.Context(), "POST", path, lineRequest{Line: "+", Cursor: 1}); err != nil || res.Status != want || strings.Contains(res.Body, "Home") {
			t.Errorf("got %+v, %v, want status %d", res, err, want)
		}
	}
}

func TestResolveDue(t *testing.T) {
	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	for line, want := range map[string]string{
		"Call due:today @phone": "Call due:2026-12-31 @phone",
		"Call due:Tomorrow":     "Call due:2027-01-01",
		"Call due:2027-02-03":   "Call due:2027-02-03",
		"Call today":            "Call today",
	} {
		if got := resolveDue(line, today); got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}
