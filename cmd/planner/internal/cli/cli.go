// Package cli holds what the planner commands have in common.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Load reads the items in the named file.
func Load[T any](name string, parse func(io.Reader) ([]T, error)) ([]T, error) {
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf(`%s not found, run "planner init" to create it`, name)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	items, err := parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return items, nil
}

// Save replaces the contents of the named file, which must exist. The file is
// left unchanged if there is an error.
func Save[T any](name string, items []T, write func(io.Writer, []T) error) (err error) {
	// Renaming over a symbolic link would replace the link and not its target.
	name, err = filepath.EvalSymlinks(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if err := write(f, items); err != nil {
		return err
	}
	if err := f.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

// Today returns the current date in local time, as midnight UTC.
func Today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ParseDate parses YYYY-MM-DD, today or tomorrow, as midnight UTC.
func ParseDate(s string) (time.Time, error) {
	switch strings.ToLower(s) {
	case "today":
		return Today(), nil
	case "tomorrow":
		return Today().AddDate(0, 0, 1), nil
	}
	date, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q, want YYYY-MM-DD, today or tomorrow", s)
	}
	return date, nil
}

// ParseNames checks project or context names given as flags. The names may start
// with prefix, "+" or "@", which is removed. Empty names are left out.
func ParseNames(prefix string, values []string) ([]string, error) {
	var names []string
	for _, value := range values {
		if value == "" {
			continue
		}
		name := strings.TrimPrefix(value, prefix)
		if name == "" || strings.ContainsFunc(name, unicode.IsSpace) {
			return nil, fmt.Errorf("invalid name %q, it can't be empty or contain spaces", value)
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// AddNames returns names followed by those in added that it doesn't have.
func AddNames(names, added []string) []string {
	names = slices.Clone(names)
	for _, name := range added {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// ReplaceNames returns the names in wanted, with those that are already in names
// first and in the same order, so that they can stay where they are in the text.
func ReplaceNames(names, wanted []string) []string {
	var kept []string
	for _, name := range names {
		if slices.Contains(wanted, name) {
			kept = append(kept, name)
		}
	}
	return AddNames(kept, wanted)
}

// MatchesAny reports whether names has any of wanted, or wanted is empty.
func MatchesAny(names, wanted []string) bool {
	return len(wanted) == 0 || slices.ContainsFunc(names, func(name string) bool {
		return slices.Contains(wanted, name)
	})
}

// ParseNumbers parses the numbers of items in a list of the given length,
// returning their indexes in order and without duplicates. The noun, such as
// "task", says what they are in errors.
func ParseNumbers(args []string, length int, noun string) ([]int, error) {
	var indexes []int
	for _, arg := range args {
		n, err := strconv.Atoi(arg)
		if err != nil {
			return nil, fmt.Errorf("invalid %s number %q", noun, arg)
		}
		if n < 1 || n > length {
			return nil, fmt.Errorf("there is no %s %d", noun, n)
		}
		indexes = append(indexes, n-1)
	}
	slices.Sort(indexes)
	return slices.Compact(indexes), nil
}

// WriteJSON writes v as indented JSON.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// FormatDate formats a date as YYYY-MM-DD, or an empty string if it's zero.
func FormatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}
