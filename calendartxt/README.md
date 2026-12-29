# calendartxt

Parses calendar.txt format, and converts it to and from iCalendar (`.ics`)

```text
2026-12-25 Christmas
2026-12-24..2026-12-26 Trip to Montreal +Family
2026-12-21 17:00 Jogging
2026-12-21 09:00-12:00 Roadmap review +Launch @office loc:"Room 4, 2nd floor"
2026-12-21 09:00..2026-12-23 17:00 Conference
2027-01-05 10:30-11:00 Team sync every:tue until:2027-06-30
```

Each line is an event: a date, an optional time, then a description. Like [todo.txt](https://github.com/todotxt/todo.txt), it can include `+projects`, `@contexts` and `key:value` tags.

## Attributes

Use quotes for values with spaces.

| Attribute        | Example                                          |
| ---------------- | ------------------------------------------------ |
| Location         | `loc:"123 Main St, Montreal"`                    |
| Coordinates      | `geo:45.5017,-73.5673`                           |
| Link             | `url:https://example.com`                        |
| Notes            | `notes:"Bring:\n- laptop"`                       |
| Attachment       | `attach:agenda.pdf`                              |
| Organizer        | `organizer:"Jane Doe <jane@example.com>"`        |
| Attendee         | `with:"Bob <bob@example.com>;accepted;optional"` |
| Status           | `status:tentative`, `confirmed` or `cancelled`   |
| Visibility       | `visibility:public`, `private` or `confidential` |
| Availability     | `show:busy` or `free`                            |
| Priority, 1 to 9 | `pri:1`                                          |
| Reminders        | `remind:1d,1h30m`                                |
| Time zone        | `tz:America/Toronto endtz:Europe/Paris`          |

## Repeating events

```text
2026-12-21 Gym every:mon,wed,fri
2026-12-21 Water the plants every:3days
2027-01-29 Pay rent every:month on:-1fri
2027-01-31 Close the books every:month monthday:-1
2027-10-11 Thanksgiving every:year month:oct on:2mon
```

| Attribute                  | Example                                      |
| -------------------------- | -------------------------------------------- |
| Frequency                  | `every:day`, `every:2weeks`, `every:mon,wed` |
| Weekdays, `-1` is the last | `on:mon`, `on:-1fri`                         |
| Days of the month          | `monthday:1,-1`                              |
| Days of the year           | `yearday:100`                                |
| Months                     | `month:jan,jul`                              |
| Pick from matching days    | `on:mon,tue,wed,thu,fri pos:-1`              |
| First day of the week      | `weekstart:sun`                              |
| End                        | `until:2027-06-30` or `count:10`             |
| Skip dates                 | `except:2027-02-02`                          |
| Add dates                  | `also:2027-02-03T14:00`                      |

To change a single occurrence, replace it using the event's `id`:

```text
2027-01-05 10:30 Team sync every:tue id:sync
2027-01-13 14:00 Team sync id:sync replaces:2027-01-12
```

## Usage

```go
events, err := calendartxt.Parse(file, time.Local)

// Events in the next week, including repeats
now := time.Now()
upcoming := calendartxt.Between(events, now, now.AddDate(0, 0, 7))

// Each occurrence has the index of the event it came from
original := events[upcoming[0].Index]

events[0].Location = "Mount Royal"
err = calendartxt.Write(out, events)
```

## iCalendar

```go
events, warnings, err := calendartxt.ParseICS(file, time.Local)
for _, w := range warnings {
	fmt.Println(w) // Drink water: hourly repeats aren't supported, left out the event
}

err = calendartxt.WriteICS(out, events)
```

| calendar.txt        | iCalendar                                            |
| ------------------- | ---------------------------------------------------- |
| `id:`               | `UID`, made from the event's contents if there's none |
| `+project`          | `CATEGORIES`, and in the title                       |
| `@context`          | In the title                                         |
| Other `key:value`   | `X-CALENDARTXT-TAG`                                  |
| `replaces:`         | `RECURRENCE-ID`                                      |
