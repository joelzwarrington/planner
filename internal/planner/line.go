package planner

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// LineKind says what a [LinePart] is for.
type LineKind int

const (
	LineText LineKind = iota
	LineDone
	LinePriority
	LineDate // or a time
	LineProject
	LineContext
	LineAttribute // a key with a meaning
	LineTag       // any other key
)

// LinePart is a part of an item's line, at line[Start:End].
type LinePart struct {
	Kind       LineKind
	Key        string // if it has one
	Start, End int
}

// FieldKind says how to choose the value of a [LineField].
type FieldKind int

const (
	FieldText   FieldKind = iota // it can only be written
	FieldDate                    // a date
	FieldChoice                  // one of the field's choices
	FieldName                    // a project or context
)

// The keys of fields that aren't written as "key:value".
const (
	KeyPriority = "("
	KeyProject  = "+"
	KeyContext  = "@"
	KeyStart    = "start" // the date at the start of an event
)

// LineField is something that a line can have, which the user can add.
type LineField struct {
	Key      string
	Name     string
	About    string // an example
	Kind     FieldKind
	Choices  []Choice
	Required bool // it can't be removed

	repeats bool // it can be there more than once
	quoted  bool // its value usually has spaces
	// replaces has the keys that don't go together with it.
	replaces []string
}

// Choice is a value for a field, which is empty to remove it.
type Choice struct{ Name, Value string }

// LineSlot is where a line has a field, at line[Start:End]. Its value is at
// line[ValueStart:ValueEnd], which can be empty or unfinished.
type LineSlot struct {
	Field                LineField
	Start, End           int
	ValueStart, ValueEnd int
}

// LineFormat is how the items of a file are written, for the user to edit one as a
// line. The lines that it's given may be unfinished, and offsets are in bytes.
type LineFormat struct {
	Example string
	Fields  []LineField
	// Today is the date for a field that starts with it, or zero for [Today].
	Today time.Time
	// Parts splits a line into its words.
	Parts func(line string) []LinePart

	describe func(line string) ([]string, error)
}

// ruleKeys are the attributes that say how an event repeats, besides "every".
var ruleKeys = []string{"on", "monthday", "yearday", "month", "pos", "weekstart"}

var (
	projectField = LineField{Key: KeyProject, Name: "Project", About: "+Family", Kind: FieldName, repeats: true}
	contextField = LineField{Key: KeyContext, Name: "Context", About: "@phone", Kind: FieldName, repeats: true}
)

// TaskLine returns the format of tasks.
func TaskLine() LineFormat {
	var priorities []Choice
	for p := 'A'; p <= 'Z'; p++ {
		priorities = append(priorities, Choice{string(p), string(p)})
	}
	return LineFormat{
		Example: "(B) Call Mom +Family @phone due:" + FormatDate(Today().AddDate(0, 0, 1)),
		Fields: []LineField{
			{Key: "due", Name: "Due date", About: "due:", Kind: FieldDate},
			{Key: KeyPriority, Name: "Priority", About: "(A)", Kind: FieldChoice, Choices: append(priorities, Choice{"No priority", ""})},
			projectField,
			contextField,
		},
		Parts:    taskParts,
		describe: describeTask,
	}
}

// EventLine returns the format of events, to edit one or a zero value.
func EventLine(editing calendartxt.Event) LineFormat {
	var repeats []Choice
	for _, c := range RepeatChoices {
		repeats = append(repeats, Choice{c.Name, c.Every})
	}
	fields := []LineField{
		{Key: KeyStart, Name: "Start date", About: "keeps the duration", Kind: FieldDate, Required: true},
		{Key: "every", Name: "Repeats", About: "every:", Kind: FieldChoice, Choices: repeats, replaces: ruleKeys},
		{Key: "until", Name: "Repeats until", About: "until:", Kind: FieldDate, replaces: []string{"count"}},
		projectField,
		contextField,
		{Key: "loc", Name: "Location", About: "loc:", quoted: true},
		{Key: "url", Name: "Link", About: "url:"},
		{Key: "notes", Name: "Notes", About: "notes:", quoted: true},
		{Key: "remind", Name: "Reminder", About: "remind:", Kind: FieldChoice, repeats: true, Choices: []Choice{
			{"5 minutes before", "5m"}, {"15 minutes before", "15m"}, {"1 hour before", "1h"}, {"1 day before", "1d"},
		}},
		{Key: "status", Name: "Status", About: "status:", Kind: FieldChoice, Choices: []Choice{
			{"Tentative", "tentative"}, {"Confirmed", "confirmed"}, {"Cancelled", "cancelled"}, {"No status", ""},
		}},
	}
	if !editing.Replaces.IsZero() { // it's a single occurrence of another event
		fields = slices.DeleteFunc(fields, func(f LineField) bool { return f.Key == "every" || f.Key == "until" })
	}
	return LineFormat{
		Example:  FormatDate(Today().AddDate(0, 0, 1)) + " 09:00-10:00 Team sync +Launch @office every:week",
		Fields:   fields,
		Parts:    eventParts,
		describe: func(line string) ([]string, error) { return describeEvent(editing, line) },
	}
}

// NewLine returns the format of a line for a new item, which is an event if
// [IsEventLine] says so and otherwise a task. A field that adds a date to the start
// of a task makes it an event.
func NewLine(line string) LineFormat {
	if IsEventLine(line) {
		return EventLine(calendartxt.Event{})
	}
	f := TaskLine()
	// As text that repeats, what a task starts with is never taken for its value.
	f.Fields = append(f.Fields, LineField{Key: KeyStart, Name: "Event date", About: "makes it an event", Kind: FieldText, repeats: true})
	return f
}

// IsEventLine reports whether a line starts with a date, as all events do. The date
// can be unfinished if there's nothing after it yet.
func IsEventLine(line string) bool {
	word, _, spaced := strings.Cut(strings.TrimLeft(line, " "), " ")
	date, _, isRange := strings.Cut(word, "..")
	const pattern = "0000-00-00"
	if len(date) > len(pattern) || len(date) < len("0000-") {
		return false
	}
	for i := range len(date) {
		if isDigit(date[i]) != (pattern[i] == '0') || pattern[i] == '-' && date[i] != '-' {
			return false
		}
	}
	return len(date) == len(pattern) || !spaced && !isRange
}

func taskParts(line string) []LinePart {
	kinds := map[todotxt.PartKind]LineKind{
		todotxt.PartDone:        LineDone,
		todotxt.PartPriority:    LinePriority,
		todotxt.PartCompletedOn: LineDate,
		todotxt.PartCreatedOn:   LineDate,
		todotxt.PartProject:     LineProject,
		todotxt.PartContext:     LineContext,
		todotxt.PartTag:         LineTag,
	}
	var parts []LinePart
	for _, p := range todotxt.Split(line) {
		kind := kinds[p.Kind]
		if p.Key == "due" {
			kind = LineDate
		}
		parts = append(parts, LinePart{kind, p.Key, p.Start, p.End})
	}
	return parts
}

func eventParts(line string) []LinePart {
	kinds := map[calendartxt.PartKind]LineKind{
		calendartxt.PartTime:      LineDate,
		calendartxt.PartProject:   LineProject,
		calendartxt.PartContext:   LineContext,
		calendartxt.PartAttribute: LineAttribute,
		calendartxt.PartTag:       LineTag,
	}
	var parts []LinePart
	for _, p := range calendartxt.Split(line) {
		kind := kinds[p.Kind]
		switch p.Key {
		case "until":
			kind = LineDate
		case "pri":
			kind = LinePriority
		}
		parts = append(parts, LinePart{kind, p.Key, p.Start, p.End})
	}
	return parts
}

// Describe returns a summary of what a line says, or what's wrong with it. That's
// [ErrEmpty] if there's no text yet.
func (f LineFormat) Describe(line string) (string, error) {
	for _, p := range f.Parts(line) {
		for _, field := range f.Fields {
			if field.Key != KeyStart && line[p.Start:p.End] == field.Key+":" {
				return "", &FieldError{field.Key, ErrEmpty}
			}
		}
	}
	words, err := f.describe(line)
	if err != nil {
		return "", err
	}
	return strings.Join(append([]string{"ok"}, words...), " · "), nil
}

func describeTask(line string) ([]string, error) {
	var t todotxt.Task
	if err := SetTaskText(&t, line); err != nil {
		return nil, err
	}
	var words []string
	if t.Done {
		words = append(words, "completed")
	}
	if t.Priority != todotxt.NoPriority {
		words = append(words, "pri "+string(rune(t.Priority)))
	}
	if due, ok := Due(t); ok {
		words = append(words, "due "+FormatDate(due))
	}
	return append(words, describeNames(t.Projects, t.Contexts)...), nil
}

func describeEvent(editing calendartxt.Event, line string) ([]string, error) {
	if !slices.ContainsFunc(calendartxt.Split(line), func(p calendartxt.Part) bool { return p.Kind != calendartxt.PartTime }) {
		return nil, ErrEmpty
	}
	e := editing
	if err := SetEventText(&e, line); err != nil {
		return nil, err
	}
	if err := checkUntil(e); err != nil {
		return nil, err
	}
	date, clock := FormatWhen(e)
	words := []string{date, clock}
	if e.Repeat != nil {
		every := RepeatRule(e)
		rule := "every " + every
		for _, c := range RepeatChoices {
			if c.Every == every {
				rule = strings.ToLower(c.Name)
			}
		}
		words = append(words, rule)
		if !e.Repeat.Until.IsZero() {
			words = append(words, "until "+FormatDate(e.Repeat.Until))
		}
	}
	return append(words, describeNames(e.Projects, e.Contexts)...), nil
}

func describeNames(projects, contexts []string) []string {
	var words []string
	add := func(n int, name string) {
		switch {
		case n == 1:
			words = append(words, "1 "+name)
		case n > 1:
			words = append(words, fmt.Sprintf("%d %ss", n, name))
		}
	}
	add(len(projects), "+project")
	add(len(contexts), "@context")
	return words
}

// WordAt returns the part of a line that the cursor is in or just after.
func (f LineFormat) WordAt(line string, cursor int) (start, end int, ok bool) {
	for _, p := range f.Parts(line) {
		if p.Start < cursor && cursor <= p.End {
			return p.Start, p.End, true
		}
	}
	return 0, 0, false
}

// SlotAt returns the field that the cursor is in or just after, if its value can be
// chosen.
func (f LineFormat) SlotAt(line string, cursor int) (LineSlot, bool) {
	for i, p := range f.Parts(line) {
		if p.Start >= cursor || cursor > p.End {
			continue
		}
		for _, field := range f.Fields {
			slot, ok := field.slot(line, p, i == 0 || i == 1 && strings.HasPrefix(line, "x "))
			if !ok || field.Kind == FieldText || cursor < slot.ValueStart || field.Key == KeyStart && cursor > slot.ValueEnd {
				continue
			}
			value := line[slot.ValueStart:slot.ValueEnd]
			return slot, field.Kind != FieldDate || value == "" || isDigit(value[0])
		}
	}
	return LineSlot{}, false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// slot returns where a field is in a part, if that's what the part is for. Only the
// first part of the line can have some fields.
func (field LineField) slot(line string, p LinePart, first bool) (LineSlot, bool) {
	word := line[p.Start:p.End]
	slot := LineSlot{Field: field, Start: p.Start, End: p.End, ValueStart: p.Start, ValueEnd: p.End}
	switch field.Key {
	case KeyStart:
		if start, _, ok := strings.Cut(word, ".."); ok {
			slot.ValueEnd = p.Start + len(start)
		}
		return slot, p.Start == firstWord(line) && isDigit(word[0])
	case KeyPriority:
		slot.ValueStart++
		if strings.HasSuffix(word, ")") {
			slot.ValueEnd--
		}
		return slot, first && strings.HasPrefix(word, "(")
	case KeyProject, KeyContext:
		slot.ValueStart++
		return slot, strings.HasPrefix(word, field.Key)
	}
	slot.ValueStart += len(field.Key) + 1
	return slot, strings.HasPrefix(word, field.Key+":")
}

func firstWord(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// Add makes room for a field in a line, in place of what's from start to end. It
// returns where the cursor goes to write the value, for which [LineFormat.SlotAt]
// has the slot. If the line has the field already, that's the one to change.
func (f LineFormat) Add(line string, start, end int, field LineField) (string, int) {
	line = line[:start] + strings.TrimLeft(line[end:], " ")
	insert := func(at int, before, after string) (string, int) {
		rest := line[at:]
		if rest != "" || field.Key == KeyPriority || field.Key == KeyStart {
			after += " "
		}
		return line[:at] + before + after + rest, at + len(before)
	}

	if !field.repeats {
		for i, p := range f.Parts(line) {
			if slot, ok := field.slot(line, p, i == 0 || i == 1 && strings.HasPrefix(line, "x ")); ok {
				cursor := slot.ValueEnd
				if value := line[slot.ValueStart:cursor]; len(value) > 1 && value[0] == '"' && strings.HasSuffix(value, `"`) {
					cursor--
				}
				return line, cursor
			}
		}
	}
	switch field.Key {
	case KeyStart:
		today := f.Today
		if today.IsZero() {
			today = Today()
		}
		return insert(0, FormatDate(today), "")
	case KeyPriority:
		if parts := f.Parts(line); len(parts) > 0 && parts[0].Kind == LineDone {
			return insert(parts[0].End+1, "(", ")")
		}
		return insert(0, "(", ")")
	case KeyProject, KeyContext:
		return insert(start, field.Key, "")
	}
	if field.quoted {
		return insert(start, field.Key+`:"`, `"`)
	}
	return insert(start, field.Key+":", "")
}

// Set changes the value in a slot of a line, and removes any other values of the
// same field. An empty one removes the field. It returns where the cursor goes to
// write what's next.
func (f LineFormat) Set(line string, slot LineSlot, value string) (string, int) {
	field := slot.Field
	if field.Key == KeyStart {
		return setStart(line, slot, value)
	}

	text := line[slot.Start:slot.ValueStart] + value
	if field.Key == KeyPriority {
		text += ")"
	}
	drop := field.replaces
	if field.Key == "every" && value == "" {
		drop = append([]string{"count", "until"}, drop...) // which need it
	}
	edits := []lineEdit{{slot.Start, slot.End, text}}
	if value == "" {
		edits[0] = removal(line, slot.Start, slot.End)
	}
	for _, p := range f.Parts(line) {
		same := !field.repeats && p.Key == field.Key
		if p.Start != slot.Start && p.Key != "" && (same || slices.Contains(drop, p.Key)) {
			edits = append(edits, removal(line, p.Start, p.End))
		}
	}
	line, cursor := applyEdits(line, edits, slot.End)
	if value == "" {
		return line, cursor
	}
	return afterSpace(line, cursor)
}

// setStart changes the date that an event starts on, and moves the one that it ends
// on by as many days.
func setStart(line string, slot LineSlot, value string) (string, int) {
	edits := []lineEdit{{slot.ValueStart, slot.ValueEnd, value}}
	oldDate, oldErr := time.Parse(time.DateOnly, line[slot.ValueStart:slot.ValueEnd])
	newDate, newErr := time.Parse(time.DateOnly, value)
	if oldErr == nil && newErr == nil {
		for _, p := range calendartxt.Split(line) {
			if p.Kind != calendartxt.PartTime {
				break
			}
			_, end, ok := strings.Cut(line[p.Start:p.End], "..")
			if date, err := time.Parse(time.DateOnly, end); ok && err == nil {
				moved := FormatDate(date.AddDate(0, 0, DaysBetween(oldDate, newDate)))
				edits = append(edits, lineEdit{p.End - len(end), p.End, moved})
			}
		}
	}
	line, cursor := applyEdits(line, edits, slot.End)
	return afterSpace(line, cursor)
}

// afterSpace moves the cursor after the space that follows it, adding one if needed.
func afterSpace(line string, cursor int) (string, int) {
	if !strings.HasPrefix(line[cursor:], " ") {
		line = line[:cursor] + " " + line[cursor:]
	}
	return line, cursor + 1
}

// lineEdit replaces line[start:end].
type lineEdit struct {
	start, end int
	text       string
}

// removal removes a word along with the space after it.
func removal(line string, start, end int) lineEdit {
	rest := line[end:]
	return lineEdit{start, len(line) - len(strings.TrimLeft(rest, " ")), ""}
}

// applyEdits makes changes that don't overlap. It returns where the text that was
// before the cursor ends.
func applyEdits(line string, edits []lineEdit, cursor int) (string, int) {
	slices.SortFunc(edits, func(a, b lineEdit) int { return cmp.Compare(a.start, b.start) })
	var b strings.Builder
	last, moved := 0, cursor
	for _, e := range edits {
		b.WriteString(line[last:e.start])
		b.WriteString(e.text)
		last = e.end
		switch {
		case e.end <= cursor:
			moved += len(e.text) - (e.end - e.start)
		case e.start < cursor: // it's in what is replaced
			moved += len(e.text) - (cursor - e.start)
		}
	}
	b.WriteString(line[last:])
	return b.String(), moved
}

// checkUntil returns an error if an event stops repeating before it starts.
func checkUntil(e calendartxt.Event) error {
	if e.Repeat != nil && !e.Repeat.Until.IsZero() && e.Repeat.Until.Before(DateOf(e.Start)) {
		return &FieldError{"until", errors.New("can't be before the event starts")}
	}
	return nil
}
