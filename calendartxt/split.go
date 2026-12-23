package calendartxt

import (
	"strings"
	"unicode"
)

// PartKind says what a [Part] is for.
type PartKind int

const (
	PartWord      PartKind = iota // of the description
	PartTime                      // a date, time or both ends of either
	PartProject                   // such as "+Launch"
	PartContext                   // such as "@office"
	PartAttribute                 // has a meaning in the format, such as "every:week"
	PartTag                       // any other key and value
)

// Part is a word of a line, which is at line[Start:End]. If its value is quoted, it
// can have spaces.
type Part struct {
	Kind       PartKind
	Key        string // of an attribute or tag
	Value      string // without the key, quotes, "+" or "@"
	Start, End int
}

// Split returns the words of a single line and what [ParseEvent] takes them for,
// such as to highlight a line while it's being written. The line doesn't have to be
// valid: a time is one if it's where that should be, and a quoted value that isn't
// closed goes on until the end.
func Split(line string) []Part {
	var parts []Part
	rest := line
	// next returns the next word, without consuming it.
	next := func() string {
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		word, _ := cutWord(rest)
		return word
	}
	add := func(p Part, length int) {
		p.Start = len(line) - len(rest)
		p.End = p.Start + length
		parts = append(parts, p)
		rest = rest[length:]
	}
	addTime := func(word string) { add(Part{Kind: PartTime, Value: word}, len(word)) }

	word := next()
	date, _, isRange := strings.Cut(word, "..")
	if _, err := parseDate(date); err == nil {
		addTime(word)
		if clock := next(); !isRange && looksLikeTime(clock) {
			addTime(clock)
			if end := next(); strings.Contains(clock, "..") && end != "" {
				addTime(end)
			}
		}
	}

	for next() != "" {
		tok, after, err := scanToken(rest)
		if err != nil {
			tok.value = strings.TrimPrefix(tok.value, `"`)
		}
		p := Part{Key: tok.key, Value: tok.value}
		if tok.key != "" {
			p.Kind = PartTag
			if _, known := attributes[tok.key]; known {
				p.Kind = PartAttribute
			}
		} else if name, ok := strings.CutPrefix(tok.value, "+"); ok && name != "" {
			p.Kind, p.Value = PartProject, name
		} else if name, ok := strings.CutPrefix(tok.value, "@"); ok && name != "" {
			p.Kind, p.Value = PartContext, name
		}
		add(p, len(rest)-len(after))
	}
	return parts
}
