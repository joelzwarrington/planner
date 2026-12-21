# ics

Converts [calendartxt](../calendartxt) events to and from iCalendar (`.ics`) files

```go
events, warnings, err := ics.Parse(file, time.Local)
for _, w := range warnings {
	fmt.Println(w) // Drink water: hourly repeats aren't supported, left out the event
}

err = ics.Write(out, events)
```

| calendar.txt        | iCalendar                                            |
| ------------------- | ---------------------------------------------------- |
| `id:`               | `UID`, made from the event's contents if there's none |
| `+project`          | `CATEGORIES`, and in the title                       |
| `@context`          | In the title                                         |
| Other `key:value`   | `X-CALENDARTXT-TAG`                                  |
| `replaces:`         | `RECURRENCE-ID`                                      |
