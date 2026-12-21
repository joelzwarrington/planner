package events

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/cmd/planner/internal/cli"
)

const dateTime = time.DateOnly + " 15:04:05"

// parseWhen resolves the date in "date" or "date HH:MM". The time is checked
// later, when the event is parsed.
func parseWhen(s string) (string, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 || len(fields) > 2 {
		return "", fmt.Errorf(`invalid time %q, want "date" or "date HH:MM"`, s)
	}
	date, err := cli.ParseDate(fields[0])
	if err != nil {
		return "", err
	}
	fields[0] = cli.FormatDate(date)
	if len(fields) == 2 && !strings.Contains(fields[1], ":") {
		return "", fmt.Errorf("invalid time %q, want HH:MM", fields[1])
	}
	return strings.Join(fields, " "), nil
}

// parseEnd is like parseWhen, but also allows a time alone, or nothing.
func parseEnd(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || isClock(s) {
		return s, nil
	}
	return parseWhen(s)
}

func isClock(s string) bool  { return strings.Contains(s, ":") && !strings.Contains(s, " ") }
func hasClock(s string) bool { return strings.Contains(s, ":") }

// parseEvent parses an event from the results of parseWhen and parseEnd, and the
// text that comes after its time.
func parseEvent(start, end, text string) (calendartxt.Event, error) {
	when := start
	switch {
	case end == "":
	case hasClock(start) != hasClock(end):
		return calendartxt.Event{}, errors.New("the start and end must either both have a time or neither")
	case isClock(end):
		when += "-" + end
	default:
		when += ".." + end
	}
	e, err := calendartxt.ParseEvent(when+" "+text, time.Local)
	if err != nil {
		return calendartxt.Event{}, err
	}
	if e.AllDay && hasClock(start) || !e.AllDay && !hasClock(start) {
		return calendartxt.Event{}, errors.New("the text can't start with a time, use --start and --end")
	}
	return e, nil
}

// splitEvent is the opposite of parseEvent.
func splitEvent(e calendartxt.Event) (start, end, text string) {
	date, text := cutWord(e.Raw())
	if e.AllDay {
		start, end, _ = strings.Cut(date, "..")
		return start, end, text
	}
	clock, text := cutWord(text)
	if first, endDate, ok := strings.Cut(clock, ".."); ok {
		endClock, text := cutWord(text)
		return date + " " + first, endDate + " " + endClock, text
	}
	first, end, _ := strings.Cut(clock, "-")
	return date + " " + first, end, text
}

func cutWord(s string) (word, rest string) {
	s = strings.TrimSpace(s)
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

// reschedule returns e with a new start, end or both, each nil to leave it. If
// only the start changes, the event keeps its duration, or loses its end when it
// changes between lasting all day and having a time.
func reschedule(e calendartxt.Event, newStart, newEnd *string) (calendartxt.Event, error) {
	start, end, text := splitEvent(e)
	var err error
	if newStart != nil {
		if start, err = parseWhen(*newStart); err != nil {
			return e, fmt.Errorf("--start: %w", err)
		}
	}
	if newEnd != nil {
		if end, err = parseEnd(*newEnd); err != nil {
			return e, fmt.Errorf("--end: %w", err)
		}
		return parseEvent(start, end, text)
	}
	if end == "" {
		return parseEvent(start, "", text)
	}

	if hasClock(start) == e.AllDay {
		return parseEvent(start, "", text)
	}
	if e.AllDay {
		first, last := utcDate(e.Start), utcDate(e.End)
		date, err := cli.ParseDate(start)
		if err != nil {
			return e, err
		}
		return parseEvent(start, cli.FormatDate(date.Add(last.Sub(first))), text)
	}
	padded := start
	if strings.Count(start, ":") == 1 {
		padded += ":00"
	}
	at, err := time.ParseInLocation(dateTime, padded, e.Start.Location())
	if err != nil {
		return e, fmt.Errorf("--start: invalid time %q, want HH:MM", start)
	}
	duration := e.End.Sub(e.Start)
	last := at.Add(duration).In(e.End.Location())
	clock := strings.TrimSuffix(last.Format(time.TimeOnly), ":00")
	if moved, err := parseEvent(start, clock, text); err == nil && moved.End.Sub(moved.Start) == duration {
		return moved, nil
	}
	return parseEvent(start, last.Format(time.DateOnly)+" "+clock, text)
}

func utcDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
