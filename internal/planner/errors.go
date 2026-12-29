package planner

import "strings"

// WithoutPackage leaves out the names of the packages that an error starts with,
// such as "calendartxt: ", as they mean nothing to the user.
func WithoutPackage(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	for _, name := range []string{"calendartxt: ", "todotxt: ", "ics: ", "ical: "} {
		message = strings.TrimPrefix(message, name)
	}
	if message == err.Error() {
		return err
	}
	return &renamedError{message, err}
}

type renamedError struct {
	message string
	err     error
}

func (e *renamedError) Error() string { return e.message }
func (e *renamedError) Unwrap() error { return e.err }
