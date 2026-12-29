package theme

import (
	"fmt"
	"strings"

	"joelw.dev/planner/internal/planner"
)

// Load returns the theme that the user chose. If there's an error, it's the default
// one, as planner still works without their choice.
func Load() (Theme, error) {
	name, _, err := planner.ThemeName()
	if err != nil || name == "" {
		return Default(), err
	}
	return Find(name)
}

// Find returns the theme with a name. If there is none, it returns the default one
// and an error that lists the names.
func Find(name string) (Theme, error) {
	var names []string
	for _, t := range All() {
		if t.Name == name {
			return t, nil
		}
		names = append(names, t.Name)
	}
	return Default(), fmt.Errorf("there is no theme %q, use %s", name, strings.Join(names, " or "))
}
