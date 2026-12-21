// Package ics converts calendar events to and from the iCalendar (.ics) format
// defined by RFC 5545.
package ics

import (
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
)

// Warning describes part of a calendar that was left out or changed by Parse.
type Warning struct {
	UID     string // the event's UID in the file, if it has one
	Summary string // the event's title
	Problem string // such as "hourly repeats aren't supported, left out the event"
}

func (w Warning) String() string {
	switch {
	case w.Summary != "":
		return w.Summary + ": " + w.Problem
	case w.UID != "":
		return w.UID + ": " + w.Problem
	}
	return w.Problem
}

const (
	dateLayout     = "20060102"
	dateTimeLayout = "20060102T150405"

	// tagProp holds one of an event's tags, as key:value.
	tagProp = "X-CALENDARTXT-TAG"
	// noAddress is used for people without an email address, as the format
	// requires one.
	noAddress = "invalid:nomail"
)

// The names used by the format for values of an event's fields.
var (
	units = map[string]calendartxt.Unit{
		"DAILY":   calendartxt.Day,
		"WEEKLY":  calendartxt.Week,
		"MONTHLY": calendartxt.Month,
		"YEARLY":  calendartxt.Year,
	}
	weekdays  = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
	responses = map[string]calendartxt.Response{
		"ACCEPTED":  calendartxt.Accepted,
		"DECLINED":  calendartxt.Declined,
		"TENTATIVE": calendartxt.Maybe,
		"DELEGATED": calendartxt.Delegated,
	}
	roles = map[string]calendartxt.Role{
		"CHAIR":           calendartxt.Chair,
		"OPT-PARTICIPANT": calendartxt.Optional,
		"NON-PARTICIPANT": calendartxt.Informed,
	}
)

// keyOf returns the key of m that has the given value, or an empty string.
func keyOf[V comparable](m map[string]V, value V) string {
	for k, v := range m {
		if v == value {
			return k
		}
	}
	return ""
}

var escaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "")

func escape(s string) string { return escaper.Replace(s) }

// unescape is lenient, since many programs don't escape text correctly.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if s[i] == 'n' || s[i] == 'N' {
				b.WriteByte('\n')
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return strings.ReplaceAll(b.String(), "\r", "")
}

// splitList splits s at commas that aren't escaped.
func splitList(s string) []string {
	var items []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case ',':
			items = append(items, s[start:i])
			start = i + 1
		}
	}
	return append(items, s[start:])
}

// onDate combines the calendar date of date with the clock reading of clock.
func onDate(date, clock time.Time) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, clock.Hour(), clock.Minute(), clock.Second(), 0, clock.Location())
}

func sameDate(a, b time.Time) bool {
	return a.Format(dateLayout) == b.Format(dateLayout)
}

// utcDate returns the calendar date of t as midnight UTC.
func utcDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
