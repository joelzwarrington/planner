package planner

import (
	"reflect"
	"testing"

	"joelw.dev/planner/todotxt"
)

func TestEventFacts(t *testing.T) {
	for line, want := range map[string][]Fact{
		"2027-01-05 Plain +Home @desk status:confirmed visibility:public show:busy": nil,
		"2027-01-05 A every:mon,tue,wed,thu,fri until:2027-06-30":                   {{Kind: FactRepeats, Text: "every weekday"}},
		"2027-01-05 A every:2weeks":                                                 {{Kind: FactRepeats, Text: "every 2 weeks"}},
		"2027-01-05 A every:3days":                                                  {{Kind: FactRepeats, Text: "every 3 days"}},
		"2027-01-05 A every:mon,wed":                                                {{Kind: FactRepeats, Text: "every mon, wed"}},
		"2027-01-05 A also:2027-01-09":                                              {{Kind: FactRepeats, Text: "on more dates"}},
		"2027-01-05 A url:https://www.a.com/b?c":                                    {{Kind: FactLink, Text: "a.com", URL: "https://www.a.com/b?c"}},
		"2027-01-05 A url:javascript:alert(1)":                                      {{Kind: FactLink, Text: "javascript:alert(1)"}},
		`2027-01-05 A organizer:"Al <al@a.com>" with:"Al <AL@a.com>;accepted" with:bo@a.com with:Cy with:Di with:Ed`: {
			{Kind: FactPeople, Text: "Al, bo@a.com, Cy, 2 more"},
		},
		"2027-01-05 10:00 A remind:1d12h,0m,-5m": {{Kind: FactReminder, Text: "1d 12h before, at the start, 5m after"}},
		`2027-01-05 A status:tentative loc:"Room 4" notes:"Agenda:\n- Hiring" attach:a.pdf attach:b.pdf visibility:private show:free`: {
			{Kind: FactStatus, Text: "tentative"},
			{Kind: FactLocation, Text: "Room 4"},
			{Kind: FactNotes, Text: "Agenda: - Hiring"},
			{Kind: FactAttachment, Text: "2 attachments"},
			{Kind: FactVisibility, Text: "private"},
			{Kind: FactFree, Text: "free"},
		},
	} {
		e := mustParseEvent(t, line)
		if got := EventFacts(e, e); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", line, got, want)
		}
	}
}

func TestTaskFacts(t *testing.T) {
	link := []Fact{{Kind: FactLink, Text: "a.com:8080", URL: "https://a.com:8080/b"}}
	for _, tt := range []struct {
		line, description string
		facts             []Fact
	}{
		{"Plain +Home due:2027-01-05", "Plain", nil},
		{"Read url:https://a.com:8080/b +Home", "Read", link},
		{"See https://a.com:8080/b for more", "See https://a.com:8080/b for more", link},
		{"url:https://a.com:8080/b", "url:https://a.com:8080/b", link},
		{"Not url:javascript:alert(1) or url:", "Not url:javascript:alert(1) or url:", nil},
	} {
		description, facts := TaskFacts(todotxt.ParseTask(tt.line))
		if description != tt.description || !reflect.DeepEqual(facts, tt.facts) {
			t.Errorf("%s: got %q, %+v, want %q, %+v", tt.line, description, facts, tt.description, tt.facts)
		}
	}
}
