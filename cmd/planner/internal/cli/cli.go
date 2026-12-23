// Package cli holds what the planner commands have in common.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"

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

// FlagError names the flag that an error from package planner is about, as its
// fields have the same names as the flags.
func FlagError(err error) error {
	if fieldErr, ok := errors.AsType[*planner.FieldError](err); ok {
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
