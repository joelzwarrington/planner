package planner

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// FactKind is what a [Fact] is about.
type FactKind string

const (
	FactStatus     FactKind = "status"
	FactRepeats    FactKind = "repeats"
	FactLocation   FactKind = "location"
	FactLink       FactKind = "link"
	FactPeople     FactKind = "people"
	FactNotes      FactKind = "notes"
	FactAttachment FactKind = "attachment"
	FactReminder   FactKind = "reminder"
	FactVisibility FactKind = "visibility"
	FactFree       FactKind = "free"
)

// Fact is something to show about an item besides its title, names and time.
type Fact struct {
	Kind FactKind
	Text string // on one line
	URL  string // to open, if it's a link to a website
}

// maxPeople is how many people a [Fact] names.
const maxPeople = 3

// TaskFacts returns what to show about a task, and its description without what's
// only a fact. Links aren't tags in the todo.txt format, so they're words of the
// description. Those written like url:https://example.com are left out of it, unless
// there's nothing else, but others may be part of a sentence.
func TaskFacts(t todotxt.Task) (description string, facts []Fact) {
	var words []string
	for _, word := range strings.Fields(t.Description) {
		link, tagged := strings.CutPrefix(word, "url:")
		f := linkFact(link)
		if f.URL != "" {
			facts = append(facts, f)
		}
		if f.URL == "" || !tagged {
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return t.Description, facts
	}
	return strings.Join(words, " "), facts
}

// EventFacts returns what to show about an event, which may be an occurrence of
// series. Otherwise they're the same.
func EventFacts(e, series calendartxt.Event) []Fact {
	var facts []Fact
	add := func(kind FactKind, text string) { facts = appendFact(facts, Fact{Kind: kind, Text: text}) }

	if e.Status == calendartxt.Tentative || e.Status == calendartxt.Cancelled {
		add(FactStatus, string(e.Status))
	}
	add(FactRepeats, repeats(series))
	add(FactLocation, e.Location)
	facts = appendFact(facts, linkFact(e.URL))
	add(FactPeople, people(e))
	add(FactNotes, e.Notes)
	switch n := len(e.Attachments); {
	case n == 1:
		add(FactAttachment, "1 attachment")
	case n > 1:
		add(FactAttachment, fmt.Sprintf("%d attachments", n))
	}
	add(FactReminder, reminders(e.Reminders))
	if e.Visibility == calendartxt.Private || e.Visibility == calendartxt.Confidential {
		add(FactVisibility, string(e.Visibility))
	}
	if e.Free {
		add(FactFree, "free")
	}
	return facts
}

// appendFact adds a fact, unless it has no text.
func appendFact(facts []Fact, f Fact) []Fact {
	if f.Text = oneLine(f.Text); f.Text == "" {
		return facts
	}
	return append(facts, f)
}

// linkFact shows only the host of a website. Other links can't be opened, as they
// may be for anything.
func linkFact(link string) Fact {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return Fact{Kind: FactLink, Text: link}
	}
	return Fact{Kind: FactLink, Text: strings.TrimPrefix(u.Host, "www."), URL: link}
}

// repeats says how often an event repeats, if it does.
func repeats(e calendartxt.Event) string {
	rule := RepeatRule(e)
	if rule == "" {
		if len(e.Also) > 0 {
			return "on more dates"
		}
		return ""
	}
	for _, c := range RepeatChoices {
		if c.Every == rule {
			return strings.ToLower(c.Name)
		}
	}
	if unit := strings.TrimLeft(rule, "0123456789"); unit != rule {
		rule = strings.TrimSuffix(rule, unit) + " " + unit
	}
	return "every " + strings.ReplaceAll(rule, ",", ", ")
}

// people names the organizer and attendees of an event.
func people(e calendartxt.Event) string {
	all := []calendartxt.Person{e.Organizer}
	for _, a := range e.Attendees {
		all = append(all, a.Person)
	}
	var names []string
	seen := make(map[string]bool)
	for _, p := range all {
		name, key := p.Name, p.Email
		if name == "" {
			name = p.Email
		}
		if key == "" {
			key = name
		}
		if key = strings.ToLower(key); key == "" || seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, name)
	}
	if more := len(names) - maxPeople; more > 0 {
		names = append(names[:maxPeople], fmt.Sprintf("%d more", more))
	}
	return strings.Join(names, ", ")
}

// reminders says how long before or after its start an event has reminders.
func reminders(all []time.Duration) string {
	var parts []string
	for _, d := range all {
		switch {
		case d > 0:
			parts = append(parts, shortDuration(d)+" before")
		case d < 0:
			parts = append(parts, shortDuration(-d)+" after")
		default:
			parts = append(parts, "at the start")
		}
	}
	return strings.Join(parts, ", ")
}

// shortDuration formats a duration of at least a second, such as 1d 12h.
func shortDuration(d time.Duration) string {
	var parts []string
	for _, unit := range []struct {
		name   string
		length time.Duration
	}{{"d", 24 * time.Hour}, {"h", time.Hour}, {"m", time.Minute}, {"s", time.Second}} {
		if n := d / unit.length; n > 0 {
			parts = append(parts, fmt.Sprintf("%d%s", n, unit.name))
			d %= unit.length
		}
	}
	return strings.Join(parts, " ")
}
