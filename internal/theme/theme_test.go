package theme

import (
	"image/color"
	"math"
	"reflect"
	"testing"

	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
)

func TestThemesAreComplete(t *testing.T) {
	for _, theme := range All() {
		if found, err := Find(theme.Name); err != nil || found.Name != theme.Name || theme.About == "" {
			t.Errorf("%q: found %q, error %v, about %q", theme.Name, found.Name, err, theme.About)
		}
		for _, isDark := range []bool{true, false} {
			v := reflect.ValueOf(theme.Tokens(isDark))
			for i := range v.NumField() {
				if v.Field(i).IsNil() {
					t.Errorf("%s, dark %v: %s has no color", theme.Name, isDark, v.Type().Field(i).Name)
				}
			}
		}
	}
}

// contrast returns the contrast ratio that WCAG defines.
func contrast(a, b color.Color) float64 {
	luminance := func(c color.Color) float64 {
		linear := func(v uint32) float64 {
			f := float64(v) / 0xffff
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.RGBA()
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func TestThemesAreReadable(t *testing.T) {
	for _, theme := range All() {
		for background, tokens := range map[string]Tokens{"#FFFFFF": theme.Light, "#1E1E1E": theme.Dark} {
			check := func(name string, text, behind color.Color) {
				t.Helper()
				if got := contrast(text, behind); got < 4.5 {
					t.Errorf("%s on %s: %s has a contrast of %.2f, want at least 4.5", theme.Name, background, name, got)
				}
			}
			terminal := lipgloss.Color(background)
			for name, text := range map[string]color.Color{
				"Muted": tokens.Muted, "Primary": tokens.Primary, "Secondary": tokens.Secondary, "Tertiary": tokens.Tertiary,
				"ListPriority": tokens.ListPriority, "ListProject": tokens.ListProject, "ListContext": tokens.ListContext,
				"Info": tokens.Info, "Success": tokens.Success, "Warning": tokens.Warning, "Destructive": tokens.Destructive,
			} {
				check(name, text, terminal)
			}
			check("Text on Surface", tokens.Text, tokens.Surface)
			check("Text on SurfaceStrong", tokens.Text, tokens.SurfaceStrong)
			check("OnPrimary", tokens.OnPrimary, tokens.Primary)
			check("OnSuccess", tokens.OnSuccess, tokens.Success)
			check("OnDestructive", tokens.OnDestructive, tokens.Destructive)
		}
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Chdir(t.TempDir())
	for _, test := range []struct {
		saved, want string
		fails       bool
	}{{"", "vivid", false}, {"mono", "mono", false}, {"gone", "vivid", true}} {
		if err := planner.SaveThemeName(test.saved, false); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(); got.Name != test.want || (err != nil) != test.fails {
			t.Errorf("%q: got %q, error %v", test.saved, got.Name, err)
		}
	}
}
