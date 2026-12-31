package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestSettingsPages(t *testing.T) {
	_, url := start(t, Config{})
	b, client := signedUpAs(t, url, "alice")
	space := "/spaces/" + firstSpace(t, client)

	// Pages have a single link, to the settings of the space if they're about one.
	for path, link := range map[string]string{
		"/spaces":           `href="/settings" aria-label="Settings" title="Settings">`,
		"/settings":         `href="/settings" aria-label="Settings" title="Settings" aria-current="page">`,
		space:               `href="` + space + `/settings" aria-label="Settings" title="Settings">`,
		space + "/calendar": `href="` + space + `/settings" aria-label="Settings" title="Settings">`,
		space + "/settings": `href="` + space + `/settings" aria-label="Settings" title="Settings" aria-current="page">`,
	} {
		header, _, _ := strings.Cut(get(t, b, path).Body, "</header>")
		if !strings.Contains(header, link) || strings.Count(header, `/settings"`) != 1 {
			t.Errorf("%s: want only the link %s in %s", path, link, header)
		}
	}

	for path, inSpace := range map[string]bool{"/settings": false, space + "/settings": true} {
		res := get(t, b, path)
		for section, want := range map[string]bool{
			"members": inSpace, "invites": inSpace,
			"passkeys": true, "computers": true, "recovery-codes": true, "preferences": true,
		} {
			if got := strings.Contains(res.Body, `<section id="`+section+`">`); got != want {
				t.Errorf("%s: has %s = %t, want %t", path, section, got, want)
			}
		}
		if !strings.Contains(res.Body, `name="next" value="`+path+`"`) {
			t.Errorf("%s: forms don't come back to it", path)
		}
	}

	// Changes go back to the page that they were made on, but not to other sites.
	for next, want := range map[string]string{
		space + "/settings":            space + "/settings",
		"/settings":                    "/settings",
		"":                             "/settings",
		"https://example.com/spaces/a": "/spaces",
	} {
		res := post(t, b, "/settings/preferences", "week-start", "sunday", "next", next)
		if res.Status != http.StatusOK || res.Path != want {
			t.Errorf("next %q: got status %d at %s, want %s", next, res.Status, res.Path, want)
		}
	}
}
