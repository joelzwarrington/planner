package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"joelw.dev/planner/internal/theme"
)

func TestChooseTheme(t *testing.T) {
	_, url := start(t, Config{})
	b := signedUp(t, url)
	wantColors := func(when string, want bool) {
		t.Helper()
		res := get(t, b, "/theme.css")
		if got := strings.Contains(res.Body, "--primary: light-dark(#6b3fd4, #b79cff);"); got != want || res.Status != http.StatusOK ||
			!strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
			t.Errorf("%s: got %+v", when, res)
		}
	}
	wantColors("by default", false)

	if res := post(t, b, "/settings/theme", "theme", "gone"); res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "there is no theme") {
		t.Errorf("unknown theme: got %+v", res)
	}
	res := post(t, b, "/settings/theme", "theme", "vivid")
	if res.Path != "/settings" || strings.Contains(res.Body, `value="vivid"`) || !strings.Contains(res.Body, `value="mono"`) {
		t.Errorf("choosing vivid: got %+v", res)
	}
	wantColors("vivid", true)

	post(t, b, "/signout")
	wantColors("signed out", true)
	if res := get(t, newBrowser(t, url), "/theme.css"); res.Body != "" {
		t.Errorf("another browser: got %q", res.Body)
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
