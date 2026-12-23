package initialize

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var messages bytes.Buffer
	cmd := NewCommand()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(&messages)
	err := cmd.ExecuteContext(t.Context())
	return messages.String(), err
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

	messages, err := run(t)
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
		if want := "✓ Created " + name + " with examples\n"; !strings.Contains(messages, want) {
			t.Errorf("messages = %q, want them to contain %q", messages, want)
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

			messages, err := run(t, "--empty")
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
			if want := "𝑖 " + existing + " already exists, skipping it\n"; !strings.Contains(messages, want) {
				t.Errorf("messages = %q, want them to contain %q", messages, want)
			}
		})
	}
}
