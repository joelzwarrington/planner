package planner

import (
	"maps"
	"slices"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/ics"
)

// ImportResult is what [ImportEvents] changed.
type ImportResult struct {
	Events  []calendartxt.Event // all events, including those that didn't change
	Added   []int               // indexes in Events
	Updated []int               // indexes in Events
	Removed []int               // indexes in the existing events
	Skipped int                 // number of imported events that changed nothing

	Warnings []ics.Warning
}

// Changed reports whether Events is different from the existing events.
func (r ImportResult) Changed() bool {
	return len(r.Added)+len(r.Updated)+len(r.Removed) > 0
}

// eventKey identifies an event. One that replaces an occurrence has the same ID
// as the event it belongs to.
type eventKey struct {
	id       string
	replaces string // a date
}

func keyOf(e calendartxt.Event) eventKey { return eventKey{e.ID, FormatDate(e.Replaces)} }

// ImportEvents adds the imported events to the existing ones, which aren't
// modified. An event that already exists is skipped, or if update is set,
// replaced while keeping its projects, contexts and tags.
//
// Updating a repeating event also removes the events that replace one of its
// occurrences if they weren't imported.
//
// Existing events without an ID are matched by the one they were given when
// exported, which only works until they're edited. Imported events without an ID
// are always added.
func ImportEvents(existing, imported []calendartxt.Event, update bool) ImportResult {
	result := ImportResult{}
	events := slices.Clone(existing)

	index := make(map[eventKey]int)
	for i, e := range existing {
		if _, exists := index[keyOf(e)]; e.ID != "" && !exists {
			index[keyOf(e)] = i
		}
	}
	for i, uid := range ics.UIDs(existing) {
		if _, exists := index[eventKey{id: uid}]; existing[i].ID == "" && !exists {
			index[eventKey{id: uid}] = i
		}
	}

	updated := make(map[int]bool)
	seen := make(map[eventKey]bool)
	series := make(map[string]bool) // IDs of existing events that were imported
	for _, e := range imported {
		warn := func(problem string) {
			result.Warnings = append(result.Warnings, ics.Warning{UID: e.ID, Summary: e.Summary(), Problem: problem})
		}
		if e.ID == "" {
			warn("it has no ID, importing it again will add a copy")
			events = append(events, e)
			continue
		}
		key := keyOf(e)
		if seen[key] {
			warn("another event in the file has the same ID, left out the event")
			result.Skipped++
			continue
		}
		seen[key] = true

		i, exists := index[key]
		if !exists {
			events = append(events, e)
			continue
		}
		if e.Replaces.IsZero() {
			series[e.ID] = true
		}
		if update {
			if merged := mergeEvent(events[i], e); merged.Raw() != events[i].Raw() {
				events[i] = merged
				updated[i] = true
				continue
			}
		}
		result.Skipped++
	}

	// A new replacement needs the event it belongs to to have the same ID.
	for _, e := range events[len(existing):] {
		if i, exists := index[eventKey{id: e.ID}]; exists && events[i].ID == "" {
			events[i].ID = e.ID
			updated[i] = true
		}
	}

	for i, e := range events {
		if update && i < len(existing) && !e.Replaces.IsZero() && series[e.ID] && !seen[keyOf(e)] {
			result.Removed = append(result.Removed, i)
			continue
		}
		if i >= len(existing) {
			result.Added = append(result.Added, len(result.Events))
		} else if updated[i] {
			result.Updated = append(result.Updated, len(result.Events))
		}
		result.Events = append(result.Events, e)
	}
	return result
}

// mergeEvent returns imported with the projects, contexts and tags of old added
// to its own.
func mergeEvent(old, imported calendartxt.Event) calendartxt.Event {
	tags := maps.Clone(old.Tags)
	if tags == nil {
		tags = make(map[string]string)
	}
	maps.Copy(tags, imported.Tags)

	merged := imported
	merged.Tags = tags
	if old.Description != imported.Description {
		merged.Projects = AddNames(imported.Projects, old.Projects)
		merged.Contexts = AddNames(imported.Contexts, old.Contexts)
		return merged
	}

	// Changing the old event instead keeps the wording of what's the same.
	merged = old
	setFields(&merged, imported)
	merged.Tags = tags
	merged.Projects = AddNames(old.Projects, imported.Projects)
	merged.Contexts = AddNames(old.Contexts, imported.Contexts)
	return merged
}

// setFields sets all fields of e to those of from, except for its description,
// projects, contexts and tags.
func setFields(e *calendartxt.Event, from calendartxt.Event) {
	e.Start, e.End, e.AllDay = from.Start, from.End, from.AllDay
	e.TimeZone, e.EndTimeZone = from.TimeZone, from.EndTimeZone
	e.Repeat, e.Also, e.Except = from.Repeat, from.Also, from.Except
	e.ID, e.Replaces = from.ID, from.Replaces
	e.Location, e.Geo, e.URL = from.Location, from.Geo, from.URL
	e.Notes, e.Attachments = from.Notes, from.Attachments
	e.Organizer, e.Attendees = from.Organizer, from.Attendees
	e.Status, e.Visibility = from.Status, from.Visibility
	e.Free, e.Priority, e.Reminders = from.Free, from.Priority, from.Reminders
}
