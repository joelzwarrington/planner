package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

// The names of preferences in the database, and the choices that aren't defaults.
const (
	themePreference      = "theme"
	weekStartPreference  = "week-start"
	timeFormatPreference = "time-format"
	listSortPreference   = "list-sort"

	weekStartSunday = "sunday"
	timeFormat12    = "12h"
	sortByPriority  = "priority"
)

// preference is something that users can choose in their settings.
type preference struct {
	Name    string
	Title   string
	About   string
	Choices []preferenceChoice // the default is first
}

type preferenceChoice struct{ Value, Label string }

// listSort can also be chosen in the list.
var listSort = preference{listSortPreference, "Sort list by", "Events don't have a priority, so they're after tasks", []preferenceChoice{{"date", "Date"}, {sortByPriority, "Priority"}}}

var preferences = func() []preference {
	var themes []preferenceChoice
	for _, t := range theme.All() {
		themes = append(themes, preferenceChoice{t.Name, t.Name})
	}
	return []preference{
		{themePreference, "Theme", "Light or dark like the rest of your device", themes},
		{weekStartPreference, "Week starts on", "In calendars and the dashboard", []preferenceChoice{{"monday", "Monday"}, {weekStartSunday, "Sunday"}}},
		{timeFormatPreference, "Time format", "You still write times like 14:30", []preferenceChoice{{"24h", "24-hour"}, {timeFormat12, "12-hour"}}},
		listSort,
	}
}()

func (p preference) has(value string) bool {
	return slices.ContainsFunc(p.Choices, func(c preferenceChoice) bool { return c.Value == value })
}

// preferenceRow is a preference with the user's choice.
type preferenceRow struct {
	preference
	Value string
}

func (s *Server) preferenceRows(r *http.Request, userID string) ([]preferenceRow, error) {
	var rows []preferenceRow
	for _, p := range preferences {
		var value string
		if p.Name == themePreference {
			t, err := s.userTheme(r, userID)
			if err != nil {
				return nil, err
			}
			value = t.Name
		} else {
			var err error
			if value, err = s.db.Preference(r.Context(), userID, p.Name); err != nil {
				return nil, err
			}
		}
		if !p.has(value) {
			value = p.Choices[0].Value
		}
		rows = append(rows, preferenceRow{p, value})
	}
	return rows, nil
}

// setPreferences saves the preferences that are in the form, and leaves others.
func (s *Server) setPreferences(w http.ResponseWriter, r *http.Request, sess *db.Session) error {
	chosen := make(map[string]string)
	for _, p := range preferences {
		value := r.PostFormValue(p.Name)
		if value == "" {
			continue
		}
		if !p.has(value) {
			return badRequest("%q isn't a choice for %s", value, p.Name)
		}
		chosen[p.Name] = value
	}
	for name, value := range chosen {
		if err := s.db.SetPreference(r.Context(), sess.UserID, name, value); err != nil {
			return err
		}
	}
	if name, ok := chosen[themePreference]; ok {
		s.setCookie(w, themeCookie, name, themeLifetime)
	}
	backToSettings(w, r, "preferences")
	return nil
}

// calendarPreferences are how a user wants to see dates and times.
type calendarPreferences struct {
	weekStart time.Weekday
	clock     planner.Clock
}

func (s *Server) calendarPreferences(ctx context.Context, userID string) (calendarPreferences, error) {
	prefs := calendarPreferences{time.Monday, planner.Clock24}
	weekStart, err := s.db.Preference(ctx, userID, weekStartPreference)
	if err != nil {
		return prefs, err
	}
	if weekStart == weekStartSunday {
		prefs.weekStart = time.Sunday
	}
	format, err := s.db.Preference(ctx, userID, timeFormatPreference)
	if format == timeFormat12 {
		prefs.clock = planner.Clock12
	}
	return prefs, err
}
