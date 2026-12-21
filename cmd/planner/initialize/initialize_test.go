package initialize

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var logs bytes.Buffer
	cmd := NewCommand()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(log.WithContext(t.Context(), log.New(&logs)))
	return logs.String(), err
}

func assertFile(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

func TestInitCreatesFilesWithExamples(t *testing.T) {
	t.Chdir(t.TempDir())

	logs, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		got, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			t.Errorf("%s is empty, want examples", name)
		}
		if want := "created with examples file=" + name; !strings.Contains(logs, want) {
			t.Errorf("logs = %q, want them to contain %q", logs, want)
		}
	}
}

func TestInitEmpty(t *testing.T) {
	t.Chdir(t.TempDir())

	if _, err := run(t, "--empty"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, "todo.txt", "")
	assertFile(t, "calendar.txt", "")
}

func TestInitKeepsExistingFiles(t *testing.T) {
	for _, existing := range files {
		t.Run(existing, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const content = "existing content\n"
			if err := os.WriteFile(existing, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			logs, err := run(t, "--empty")
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range files {
				want := ""
				if name == existing {
					want = content
				}
				assertFile(t, name, want)
			}
			if want := "already exists, skipping file=" + existing; !strings.Contains(logs, want) {
				t.Errorf("logs = %q, want them to contain %q", logs, want)
			}
		})
	}
}
