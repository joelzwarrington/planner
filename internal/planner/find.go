package planner

import (
	"slices"
	"strings"
	"unicode"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// SearchTasks returns the indexes of the tasks that match a query, in order. A task
// matches if its description, projects and contexts have every word of the query,
// in any case. If none do, the words can also be abbreviated, such as "dntst" for
// "dentist".
func SearchTasks(tasks []todotxt.Task, query string) []int {
	texts := make([]string, len(tasks))
	for i, t := range tasks {
		title, details := TaskTitle(t)
		texts[i] = title + " " + details
	}
	return search(texts, query)
}

// SearchEvents is like [SearchTasks], but for events, which also match by location.
// Events that replace an occurrence of another one that matches are left out, as
// they belong to it.
func SearchEvents(events []calendartxt.Event, query string) []int {
	texts := make([]string, len(events))
	for i, e := range events {
		title, details := EventTitle(e)
		texts[i] = title + " " + details
	}
	found := search(texts, query)
	series := make(map[string]bool) // IDs of the matches
	for _, i := range found {
		if e := events[i]; e.ID != "" && e.Replaces.IsZero() {
			series[e.ID] = true
		}
	}
	return slices.DeleteFunc(found, func(i int) bool {
		return !events[i].Replaces.IsZero() && series[events[i].ID]
	})
}

// search returns the indexes of the texts that have every word of query, or of
// those that have them abbreviated if there are none.
func search(texts []string, query string) []int {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	for _, matches := range []func(text, word string) bool{strings.Contains, hasAbbreviated} {
		var found []int
		for i, text := range texts {
			text = strings.ToLower(text)
			if !slices.ContainsFunc(words, func(word string) bool { return !matches(text, word) }) {
				found = append(found, i)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

// hasAbbreviated reports whether a single word of text starts with the same letter
// as short, and has the rest of its letters in order. Looking for them in all of the
// text would match almost anything that's long enough.
func hasAbbreviated(text, short string) bool {
	notWord := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }
	want := []rune(strings.TrimLeftFunc(short, notWord))
	if len(want) == 0 {
		return false
	}
	return slices.ContainsFunc(strings.Fields(text), func(word string) bool {
		n := 0
		for i, r := range []rune(strings.TrimLeftFunc(word, notWord)) {
			if n < len(want) && r == want[n] {
				n++
			} else if i == 0 {
				return false
			}
		}
		return n == len(want)
	})
}
