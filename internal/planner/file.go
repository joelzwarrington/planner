package planner

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// The names of the files, which are in the current directory.
const (
	TasksFile  = "todo.txt"
	EventsFile = "calendar.txt"
)

// Create creates an empty file. If name already exists, it's left unchanged
// and the error matches [fs.ErrExist].
func Create(name string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// LoadTasks reads TasksFile.
func LoadTasks() ([]todotxt.Task, error) { return load(TasksFile, todotxt.Parse) }

// SaveTasks replaces the contents of TasksFile, which must exist. The file is
// left unchanged if there is an error.
func SaveTasks(tasks []todotxt.Task) error { return save(TasksFile, tasks, todotxt.Write) }

// LoadEvents reads EventsFile.
func LoadEvents() ([]calendartxt.Event, error) {
	return load(EventsFile, func(r io.Reader) ([]calendartxt.Event, error) {
		return calendartxt.Parse(r, time.Local)
	})
}

// SaveEvents replaces the contents of EventsFile, which must exist. The file is
// left unchanged if there is an error.
func SaveEvents(events []calendartxt.Event) error {
	return save(EventsFile, events, calendartxt.Write)
}

// load reads the items in the named file.
func load[T any](name string, parse func(io.Reader) ([]T, error)) ([]T, error) {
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

// save replaces the contents of the named file, which must exist. The file is
// left unchanged if there is an error.
func save[T any](name string, items []T, write func(io.Writer, []T) error) error {
	return replaceFile(name, func(w io.Writer) error { return write(w, items) })
}

// WriteFile creates the named file, or replaces its contents, with what write
// writes. If there is an error, an existing file is left unchanged and a new one
// isn't created.
func WriteFile(name string, write func(io.Writer) error) error {
	err := Create(name)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	created := err == nil
	if err := replaceFile(name, write); err != nil {
		if created {
			os.Remove(name)
		}
		return err
	}
	return nil
}

// replaceFile is like [WriteFile], but the file must exist.
func replaceFile(name string, write func(io.Writer) error) (err error) {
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
	if err := write(f); err != nil {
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
