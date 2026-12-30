package server

import (
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func TestManifest(t *testing.T) {
	_, url := start(t, Config{})
	b := newBrowser(t, url)
	const link = `<link rel="manifest" href="/manifest.webmanifest">`
	if res := get(t, b, "/login"); !strings.Contains(res.Body, link) ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "manifest-src 'self'") {
		t.Errorf("login page: got %+v", res)
	}

	res := get(t, b, "/manifest.webmanifest")
	if res.Status != http.StatusOK || res.Header.Get("Content-Type") != "application/manifest+json" {
		t.Errorf("got %+v", res)
	}
	var manifest struct {
		StartURL string `json:"start_url"`
		Icons    []struct{ Src, Sizes, Type string }
	}
	if err := json.Unmarshal([]byte(res.Body), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Icons) == 0 {
		t.Error("there are no icons")
	}
	for _, icon := range manifest.Icons {
		res := get(t, b, icon.Src)
		config, err := png.DecodeConfig(strings.NewReader(res.Body))
		if err != nil {
			t.Errorf("%s: %v", icon.Src, err)
			continue
		}
		if size := fmt.Sprintf("%dx%d", config.Width, config.Height); size != icon.Sizes || res.Header.Get("Content-Type") != icon.Type {
			t.Errorf("%s: got %s of type %s, want %s of type %s", icon.Src, size, res.Header.Get("Content-Type"), icon.Sizes, icon.Type)
		}
	}

	if err := b.SignUp(t.Context(), "joel", ""); err != nil {
		t.Fatal(err)
	}
	space := get(t, b, manifest.StartURL)
	if space.Status != http.StatusOK || !strings.HasPrefix(space.Path, "/spaces/") {
		t.Errorf("started at %s with status %d, not at the space", space.Path, space.Status)
	}
	// A home screen icon for the dashboard has to open it, rather than the start URL.
	if res := get(t, b, space.Path+"/dashboard"); res.Status != http.StatusOK || strings.Contains(res.Body, `rel="manifest"`) ||
		!strings.Contains(res.Body, `rel="apple-touch-icon"`) {
		t.Errorf("dashboard: got %+v", res)
	}
}
