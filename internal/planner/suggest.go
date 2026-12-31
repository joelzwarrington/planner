package planner

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// MenuPrefix starts a word that searches for what can be added to a line.
const MenuPrefix = "/"

// Suggestion is something that the user can choose while writing a line.
type Suggestion struct {
	Name, About string
	Value       string     // for [LineFormat.Set]
	Field       *LineField // for [LineFormat.Add] instead, if it's from the menu
}

// ItemNames returns the projects and contexts of items, by their prefix.
func ItemNames(tasks []todotxt.Task, events []calendartxt.Event) map[string][]NameCount {
	var projects, contexts [][]string
	for _, t := range tasks {
		projects, contexts = append(projects, t.Projects), append(contexts, t.Contexts)
	}
	for _, e := range events {
		projects, contexts = append(projects, e.Projects), append(contexts, e.Contexts)
	}
	return map[string][]NameCount{KeyProject: CountNames(projects), KeyContext: CountNames(contexts)}
}

// Suggestions returns all values to choose from for a field, given the result of
// [ItemNames]. There are none for dates.
func (field LineField) Suggestions(names map[string][]NameCount) []Suggestion {
	var all []Suggestion
	if field.Kind == FieldName {
		for _, n := range names[field.Key] {
			about := strconv.Itoa(n.Count) + " items"
			if n.Count == 1 {
				about = "1 item"
			}
			all = append(all, Suggestion{Name: n.Name, About: about, Value: n.Name})
		}
		return all
	}
	for _, c := range field.Choices {
		s := Suggestion{Name: c.Name, Value: c.Value}
		if c.Value != c.Name {
			s.About = c.Value
		}
		all = append(all, s)
	}
	return all
}

// Menu returns the fields that match what's written after [MenuPrefix].
func (f LineFormat) Menu(query string) []Suggestion {
	var all []Suggestion
	for _, field := range f.Fields {
		all = append(all, Suggestion{Name: field.Name, About: field.About, Value: field.Key, Field: &field})
	}
	return FilterSuggestions(all, query)
}

// FilterSuggestions returns the suggestions that have the text, with those that
// start with it first.
func FilterSuggestions(all []Suggestion, text string) []Suggestion {
	text = strings.ToLower(text)
	rank := func(s Suggestion) int {
		name, value := strings.ToLower(s.Name), strings.ToLower(s.Value)
		switch {
		case strings.HasPrefix(name, text), value != "" && strings.HasPrefix(value, text):
			return 0
		case strings.Contains(name, text):
			return 1
		}
		return 2
	}
	var found []Suggestion
	for _, s := range all {
		if rank(s) < 2 {
			found = append(found, s)
		}
	}
	slices.SortStableFunc(found, func(a, b Suggestion) int { return cmp.Compare(rank(a), rank(b)) })
	return found
}
