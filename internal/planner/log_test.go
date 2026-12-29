package planner

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

func TestLogHandler(t *testing.T) {
	t.Chdir(t.TempDir())
	logger := slog.New(NewLogHandler())
	logger.Info("elsewhere")
	if _, err := os.Stat(stateDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got error %v, want no %s without files", err, stateDir)
	}

	if _, err := InitFile(TasksFile, false); err != nil {
		t.Fatal(err)
	}
	logger.Debug("here")
	got, err := os.ReadFile(LogFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "elsewhere") || !strings.Contains(string(got), `"msg":"here"`) {
		t.Errorf("got %s", got)
	}
	if ignored, err := os.ReadFile(filepath.Join(stateDir, ".gitignore")); err != nil || string(ignored) != "*\n" {
		t.Errorf("got .gitignore %q, error %v", ignored, err)
	}
	if info, err := os.Stat(LogFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("got %v, error %v, want a file that only the user can read", info, err)
	}
}

func TestTaskLog(t *testing.T) {
	task := todotxt.ParseTask("(B) 2026-12-29 Call Mom +Family due:2026-12-30 id:abc")
	for verb, want := range map[string]string{
		"Added":   "Added task 'Call Mom'",
		"Removed": "Removed task '(B) 2026-12-29 Call Mom +Family due:2026-12-30'",
	} {
		if got := TaskLog(verb, task); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSyncedChangeString(t *testing.T) {
	for want, c := range map[string]SyncedChange{
		"Sent new task 'Call Mom'":       {KindTasks, syncer.Change{Op: syncer.Create, Sent: true, Item: syncer.Item{Text: "Call Mom id:abc"}}},
		"Received changed event 'Party'": {KindEvents, syncer.Change{Op: syncer.Update, Item: syncer.Item{Text: "2026-12-31 Party id:abc"}}},
	} {
		if got := c.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
