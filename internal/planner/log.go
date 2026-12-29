package planner

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// stateDir is what planner keeps about the current directory.
const stateDir = ".planner"

// LogFile has what planner did in the current directory, as lines of JSON.
var LogFile = filepath.Join(stateDir, "logs", "planner.log")

// NewLogHandler returns a handler that writes everything to LogFile, unless the
// current directory has nothing of planner's. That way, using planner elsewhere,
// such as for its version, doesn't leave anything behind.
func NewLogHandler() slog.Handler {
	w := &logWriter{file: lumberjack.Logger{Filename: LogFile, MaxSize: 10, MaxBackups: 1}} // in MB
	return slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})
}

// logWriter creates its file once it's needed, as the command that's running may be
// what creates the user's files.
type logWriter struct {
	file  lumberjack.Logger
	ready bool // not guarded, as slog's handlers only write one at a time
}

func (w *logWriter) Write(p []byte) (int, error) {
	if !w.ready {
		if len(MissingFiles()) == 2 && !Linked() {
			return len(p), nil
		}
		if err := createStateDir(); err != nil {
			return 0, err
		}
		w.ready = true
	}
	return w.file.Write(p)
}

// createStateDir creates stateDir if needed, and keeps it out of the user's
// repository, if there is one.
func createStateDir() error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	ignore := filepath.Join(stateDir, ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(ignore, []byte("*\n"), 0o600)
	}
	return nil
}

// TaskLog returns what to log about a task, such as "Added task 'Call Mom'". If it was
// removed, that has all of the task, so that the user can add it again.
func TaskLog(verb string, t todotxt.Task) string {
	text, _ := TaskTitle(t)
	if isRemoval(verb) {
		text = TaskText(t)
	}
	return verb + " task '" + text + "'"
}

// EventLog is like [TaskLog], for an event.
func EventLog(verb string, e calendartxt.Event) string {
	text, _ := EventTitle(e)
	if isRemoval(verb) {
		text = EventText(e)
	}
	return verb + " event '" + text + "'"
}

func isRemoval(verb string) bool { return strings.HasSuffix(strings.ToLower(verb), "removed") }
