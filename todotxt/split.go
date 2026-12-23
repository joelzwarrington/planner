package todotxt

import (
	"strings"
	"unicode"
)

// PartKind says what a [Part] is for.
type PartKind int

const (
	PartWord        PartKind = iota // of the description
	PartDone                        // the "x" of a completed task
	PartPriority                    // such as "(A)"
	PartCompletedOn                 // a date
	PartCreatedOn                   // a date
	PartProject                     // such as "+Garden"
	PartContext                     // such as "@phone"
	PartTag                         // such as "due:2027-01-31"
)

// Part is a word of a line, which is at line[Start:End].
type Part struct {
	Kind       PartKind
	Key        string // of a tag
	Value      string // without the key, "+", "@" or parentheses
	Start, End int
}

// Split returns the words of a single line and what [ParseTask] takes them for, such
// as to highlight a line while it's being written. For that, a priority or date at
// the end of a line is one if it has a space after it, although a task needs text.
func Split(line string) []Part {
	padded := line
	if strings.HasSuffix(line, " ") {
		padded += "x" // as if the text is written already
	}
	t, text := parseFields(padded)
	textStart := len(padded) - len(text)

	var leading []PartKind // in the order that they're written
	if t.Done {
		leading = append(leading, PartDone)
	}
	if t.Priority != NoPriority {
		leading = append(leading, PartPriority)
	}
	if !t.CompletedOn.IsZero() {
		leading = append(leading, PartCompletedOn)
	}
	if !t.CreatedOn.IsZero() {
		leading = append(leading, PartCreatedOn)
	}

	var parts []Part
	for start := 0; start < len(line); {
		if skip := strings.IndexFunc(line[start:], func(r rune) bool { return !unicode.IsSpace(r) }); skip < 0 {
			break
		} else {
			start += skip
		}
		end := len(line)
		if n := strings.IndexFunc(line[start:], unicode.IsSpace); n >= 0 {
			end = start + n
		}
		p := Part{Value: line[start:end]}
		if start < textStart && len(parts) < len(leading) {
			if p.Kind = leading[len(parts)]; p.Kind == PartPriority {
				p.Value = strings.Trim(p.Value, "()")
			}
		} else {
			p = splitWord(p.Value)
		}
		p.Start, p.End = start, end
		parts = append(parts, p)
		start = end
	}
	return parts
}

// splitWord returns what a word after the leading fields is, without its place.
func splitWord(word string) Part {
	if name, ok := strings.CutPrefix(word, "+"); ok && name != "" {
		return Part{Kind: PartProject, Value: name}
	}
	if name, ok := strings.CutPrefix(word, "@"); ok && name != "" {
		return Part{Kind: PartContext, Value: name}
	}
	if key, value, ok := parseTag(word); ok {
		return Part{Kind: PartTag, Key: key, Value: value}
	}
	return Part{Value: word}
}
