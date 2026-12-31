package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"joelw.dev/planner/internal/server/servertest"
	"joelw.dev/planner/internal/theme"
)

func TestChooseTheme(t *testing.T) {
	_, url := start(t, Config{})
	b := signedUp(t, url)
	wantColors := func(when string, want bool) {
		t.Helper()
		res := get(t, b, "/theme.css")
		if got := strings.Contains(res.Body, "--primary: light-dark(#18181b, #f4f4f5);"); got != want || res.Status != http.StatusOK ||
			!strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
			t.Errorf("%s: got %+v", when, res)
		}
	}
	wantColors("by default", true)

	if res := post(t, b, "/settings/preferences", "theme", "gone"); res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "a choice for theme") {
		t.Errorf("unknown theme: got %+v", res)
	}
	res := post(t, b, "/settings/preferences", "theme", "mono")
	if res.Path != "/settings" || !strings.Contains(res.Body, `value="mono" aria-pressed="true"`) || !strings.Contains(res.Body, `value="vivid" aria-pressed="false"`) {
		t.Errorf("choosing mono: got %+v", res)
	}
	wantColors("mono", false)

	post(t, b, "/signout")
	wantColors("signed out", false)
	b = newBrowser(t, url)
	wantColors("another browser", true)
}

// The theme that a user chose is for all of their browsers.
func TestThemeInOtherBrowsers(t *testing.T) {
	_, url := start(t, Config{})
	const vivid = "--primary: light-dark(#18181b, #f4f4f5);"
	wantVivid := func(when string, b *servertest.Browser, want bool) {
		t.Helper()
		if res := get(t, b, "/theme.css"); strings.Contains(res.Body, vivid) != want {
			t.Errorf("%s: got %+v", when, res)
		}
	}
	laptop := signedUp(t, url)
	phone := newBrowser(t, url)
	if err := phone.Use(t.Context(), "/login", laptop.Passkeys[0]); err != nil {
		t.Fatal(err)
	}

	post(t, laptop, "/settings/preferences", "theme", "mono")
	wantVivid("chosen on the laptop", phone, false)
	if res := get(t, phone, "/settings"); !strings.Contains(res.Body, `value="mono" aria-pressed="true"`) {
		t.Errorf("settings: got %+v", res)
	}
	post(t, phone, "/signout")
	wantVivid("signed out", phone, false)

	// The default is a choice too, rather than the lack of one.
	post(t, laptop, "/settings/preferences", "theme", "vivid")
	wantVivid("signed out of an account that changed", phone, false)
	if err := phone.Use(t.Context(), "/login", laptop.Passkeys[0]); err != nil {
		t.Fatal(err)
	}
	wantVivid("signed in again", phone, true)

	other, _ := signedUpAs(t, url, "bob")
	wantVivid("another user", other, true)
}

// Users who chose a theme when only the browser knew it keep it.
func TestThemeOnlyInBrowser(t *testing.T) {
	s, url := start(t, Config{})
	b := signedUp(t, url)
	post(t, b, "/settings/preferences", "theme", "mono")
	exec(t, s, "DELETE FROM preferences")
	if res := get(t, b, "/theme.css"); res.Body != "" {
		t.Error("got the default theme")
	}
	if res := get(t, b, "/settings"); !strings.Contains(res.Body, `value="mono" aria-pressed="true"`) {
		t.Errorf("settings: got %+v", res)
	}
}

// A theme can only set variables that style.css has a default for.
func TestStylesheetVariables(t *testing.T) {
	css, err := webFiles.ReadFile("web/static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range theme.All() {
		for _, name := range regexp.MustCompile(`--[a-z-]+:`).FindAllString(stylesheet(th), -1) {
			if !strings.Contains(string(css), "  "+name) {
				t.Errorf("%s: style.css has no %s", th.Name, name)
			}
		}
	}
}

func TestMarkNames(t *testing.T) {
	got := markNames(`<b>Room · +Family @phone 1 + 1`)
	want := `&lt;b&gt;Room · <span class="project">+Family</span> <span class="context">@phone</span> 1 + 1`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
