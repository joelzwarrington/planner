package planner

import (
	"fmt"
	"strings"
	"time"
)

// exampleTasks returns example tasks in the todo.txt format, due around today,
// which is midnight UTC. They show what tasks can have.
func exampleTasks(today time.Time) string {
	day := dayFormatter(today)
	return lines(
		"(A) "+day(-1)+" Book flights for the trip +Travel @computer due:"+day(2),
		"(B) Review the roadmap draft +Launch @office due:"+day(0),
		"(B) Call the dentist to reschedule @phone due:"+day(1),
		"(C) Buy groceries for the dinner party +Party @errands due:"+day(5),
		day(-2)+" Renew passport +Travel @errands due:"+day(14),
		"Water the plants @home",
		`Read "The Pragmatic Programmer" +Reading`,
		"x "+day(0)+" "+day(-3)+" Set up planner +Planner",
	)
}

// exampleEvents returns example events in the calendar.txt format, around today,
// which is midnight UTC. They're in local time, and show what events can have.
func exampleEvents(today time.Time) string {
	day := dayFormatter(today)
	nextMonth := time.Date(today.Year(), today.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return lines(
		day(0)+" 09:00-09:15 Daily standup +Launch every:mon,tue,wed,thu,fri url:https://meet.example.com/standup remind:5m",
		day(0)+` 12:30-13:30 Lunch with Sam loc:"Café Olimpico, Montreal" with:"Sam <sam@example.com>;accepted"`,
		day(1)+` 14:00-15:30 Roadmap review +Launch @office loc:"Room 4, 2nd floor" organizer:"Alex <alex@example.com>" with:"Sam <sam@example.com>;maybe;optional" notes:"Agenda:\n- Goals for next quarter\n- Hiring" remind:1h`,
		day(2)+" 18:00-18:45 Jogging every:week show:free",
		day(3)+" Dad's birthday every:year remind:1d",
		day(4)+".."+day(7)+` Trip to Quebec City +Travel loc:"Quebec City"`,
		day(5)+" 19:00-23:00 Dinner party +Party @home status:tentative",
		day(9)+" 10:00-11:00 Dentist appointment visibility:private remind:1d,1h",
		day(12)+" 18:30.."+day(13)+" 07:45 Flight to Paris +Travel tz:America/Toronto endtz:Europe/Paris",
		nextMonth.Format(time.DateOnly)+" Pay rent every:month",
	)
}

// dayFormatter returns a function that formats the date some days after today.
func dayFormatter(today time.Time) func(days int) string {
	return func(days int) string { return FormatDate(today.AddDate(0, 0, days)) }
}

// lines joins lines, ending each with a newline.
func lines(l ...string) string { return strings.Join(l, "\n") + "\n" }

// exampleItems returns the example items for TasksFile or EventsFile.
func exampleItems(name string, today time.Time) (string, error) {
	switch name {
	case TasksFile:
		return exampleTasks(today), nil
	case EventsFile:
		return exampleEvents(today), nil
	}
	return "", fmt.Errorf("no examples for %s", name)
}
