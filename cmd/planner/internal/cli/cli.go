// Package cli holds what the planner commands have in common.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"joelw.dev/planner/internal/planner"
)

// ParseNumbers parses the numbers of items in a list of the given length,
// returning their indexes in order and without duplicates. The noun, such as
// "task", says what they are in errors.
func ParseNumbers(args []string, length int, noun string) ([]int, error) {
	var indexes []int
	for _, arg := range args {
		n, err := strconv.Atoi(arg)
		if err != nil {
			return nil, fmt.Errorf("%q isn't a %s number, use one from \"planner %ss\"", arg, noun, noun)
		}
		if length == 0 {
			return nil, fmt.Errorf("there are no %ss", noun)
		}
		if n < 1 || n > length {
			return nil, fmt.Errorf("there is no %s %d, use a number from 1 to %d", noun, n, length)
		}
		indexes = append(indexes, n-1)
	}
	slices.Sort(indexes)
	return slices.Compact(indexes), nil
}

// FindItems returns the indexes of the items that args are for, which is either
// numbers as in [ParseNumbers], or words to search for. Those have to match one
// item, or the error lists the ones that they do. The text of an item is for that.
func FindItems[T any](args []string, items []T, noun string, search func([]T, string) []int, text func(T) string) ([]int, error) {
	if !slices.ContainsFunc(args, func(arg string) bool { return !isNumber(arg) }) {
		return ParseNumbers(args, len(items), noun)
	}
	query := strings.Join(args, " ")
	found := search(items, query)
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no %s matches %q", noun, query)
	case 1:
		return found, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "multiple %ss match %q:", noun, query)
	width := len(strconv.Itoa(slices.Max(found) + 1))
	for _, i := range found {
		fmt.Fprintf(&b, "\n%-*d  %s", width, i+1, text(items[i]))
	}
	fmt.Fprintf(&b, "\nuse the number of one, such as %d", found[0]+1)
	return nil, errors.New(b.String())
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// DefaultTo makes cmd do the same as sub, and take the same flags, when it's run
// without a subcommand.
func DefaultTo(cmd, sub *cobra.Command) {
	cmd.RunE = sub.RunE
	cmd.Flags().AddFlagSet(sub.Flags())
}

// WriteJSON writes v as indented JSON.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// FlagError names the flag that an error from package planner is about, as its
// fields have the same names as the flags.
func FlagError(err error) error {
	if fieldErr, ok := errors.AsType[*planner.FieldError](err); ok {
		if fieldErr.Field == "text" { // which is an argument
			return fmt.Errorf("the text %w", fieldErr.Err)
		}
		return fmt.Errorf("--%s: %w", fieldErr.Field, fieldErr.Err)
	}
	return err
}

// LocalFlagsChanged reports whether any of the command's own flags were set,
// leaving out those it inherits, such as --log-level.
func LocalFlagsChanged(cmd *cobra.Command) bool {
	changed := false
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		changed = changed || f.Changed
	})
	return changed
}

// NonEmpty returns a pointer to s, or nil if it's empty.
func NonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
