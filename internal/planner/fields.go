package planner

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// FieldError is an error with the value given for a field.
type FieldError struct {
	Field string // such as "due"
	Err   error
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

// Today returns the current date in local time, as midnight UTC.
func Today() time.Time { return DateOf(time.Now()) }

// DateOf returns the date of t in its own location, as midnight UTC.
func DateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ParseDate parses YYYY-MM-DD, today or tomorrow, as midnight UTC.
func ParseDate(s string) (time.Time, error) {
	switch strings.ToLower(s) {
	case "today":
		return Today(), nil
	case "tomorrow":
		return Today().AddDate(0, 0, 1), nil
	}
	date, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q, want YYYY-MM-DD, today or tomorrow", s)
	}
	return date, nil
}

// FormatDate formats a date as YYYY-MM-DD, or an empty string if it's zero.
func FormatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

// ParseNames checks project or context names given by the user. The names may start
// with prefix, "+" or "@", which is removed. Empty names are left out.
func ParseNames(prefix string, values []string) ([]string, error) {
	var names []string
	for _, value := range values {
		if value == "" {
			continue
		}
		name := strings.TrimPrefix(value, prefix)
		if name == "" || strings.ContainsFunc(name, unicode.IsSpace) {
			return nil, fmt.Errorf("invalid name %q, it can't be empty or contain spaces", value)
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// AddNames returns names followed by those in added that it doesn't have.
func AddNames(names, added []string) []string {
	names = slices.Clone(names)
	for _, name := range added {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// ReplaceNames returns the names in wanted, with those that are already in names
// first and in the same order, so that they can stay where they are in the text.
func ReplaceNames(names, wanted []string) []string {
	var kept []string
	for _, name := range names {
		if slices.Contains(wanted, name) {
			kept = append(kept, name)
		}
	}
	return AddNames(kept, wanted)
}

// MatchesAny reports whether names has any of wanted, or wanted is empty.
func MatchesAny(names, wanted []string) bool {
	return len(wanted) == 0 || slices.ContainsFunc(names, func(name string) bool {
		return slices.Contains(wanted, name)
	})
}

// NameCount is a project or context, and how many items have it.
type NameCount struct {
	Name  string
	Count int
}

// CountNames counts the names in the lists of several items, with the most common
// ones first and others in alphabetical order.
func CountNames(lists [][]string) []NameCount {
	counts := make(map[string]int)
	for _, names := range lists {
		for i, name := range names {
			if !slices.Contains(names[:i], name) {
				counts[name]++
			}
		}
	}
	var sorted []NameCount
	for name, count := range counts {
		sorted = append(sorted, NameCount{name, count})
	}
	slices.SortFunc(sorted, func(a, b NameCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
	})
	return sorted
}

// setNames changes the projects and contexts to those that mergeNames returns,
// unless the given ones are nil.
func setNames(projects, contexts *[]string, givenProjects, givenContexts []string, mergeNames func(old, given []string) []string) error {
	if givenProjects != nil {
		names, err := ParseNames("+", givenProjects)
		if err != nil {
			return &FieldError{"project", err}
		}
		*projects = mergeNames(*projects, names)
	}
	if givenContexts != nil {
		names, err := ParseNames("@", givenContexts)
		if err != nil {
			return &FieldError{"context", err}
		}
		*contexts = mergeNames(*contexts, names)
	}
	return nil
}
