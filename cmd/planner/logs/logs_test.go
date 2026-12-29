package logs

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"charm.land/log/v2"

	"joelw.dev/planner/internal/planner"
)

func run(ctx context.Context, out io.Writer, level log.Level, args ...string) (messages string, err error) {
	logger := log.New(io.Discard)
	logger.SetLevel(level)
	var shown bytes.Buffer
	cmd := NewCommand()
	cmd.Flags().String("log-level", "info", "") // which the root command has
	cmd.SetArgs(args)
	cmd.SetOut(out)
	cmd.SetErr(&shown)
	err = cmd.ExecuteContext(log.WithContext(ctx, logger))
	return shown.String(), err
}

func newLogger(t *testing.T) *slog.Logger {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.WriteFile(planner.TasksFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return slog.New(planner.NewLogHandler())
}

func TestLogs(t *testing.T) {
	logger := newLogger(t)
	logger.Debug("one", "command", "planner sync")
	logger.Info("two\x1b[2J")
	logger.Warn("three\nlines")
	logger.Error("four", "error", "a\x1b[2J")

	tests := []struct {
		name  string
		level log.Level
		args  []string
		want  []string
	}{
		{"all", log.InfoLevel, nil, []string{`DEBUG one command="planner sync"`, "INFO  two [2J", "WARN  three", "  lines", `ERROR four error="a\x1b[2J"`}},
		{"level", log.ErrorLevel, []string{"--log-level", "error"}, []string{`ERROR four error="a\x1b[2J"`}},
		{"last", log.InfoLevel, []string{"-n", "1"}, []string{`ERROR four error="a\x1b[2J"`}},
		{"last of a level", log.WarnLevel, []string{"-n", "2", "--log-level", "warn"}, []string{"WARN  three", "  lines", `ERROR four error="a\x1b[2J"`}},
		{"none", log.InfoLevel, []string{"-n", "0"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if _, err := run(t.Context(), &out, tt.level, tt.args...); err != nil {
				t.Fatal(err)
			}
			var got []string
			for line := range strings.Lines(out.String()) {
				line = strings.TrimSuffix(line, "\n")
				if !strings.HasPrefix(line, " ") {
					date := line[:len(log.DefaultTimeFormat)]
					if _, err := time.Parse(log.DefaultTimeFormat, date); err != nil {
						t.Error(err)
					}
					line = line[len(date)+1:]
				}
				got = append(got, line)
			}
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("got\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestNoLogs(t *testing.T) {
	t.Chdir(t.TempDir())
	messages, err := run(t.Context(), io.Discard, log.InfoLevel)
	if err != nil || !strings.Contains(messages, "no logs") {
		t.Errorf("got %q, error %v", messages, err)
	}
}

// lines sends what's written to it.
type lines chan string

func (l lines) Write(p []byte) (int, error) {
	l <- string(p)
	return len(p), nil
}

func TestFollow(t *testing.T) {
	logger := newLogger(t)
	logger.Info("before")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out, done := make(lines, 10), make(chan error, 1)
	go func() {
		_, err := run(ctx, out, log.InfoLevel, "--follow")
		done <- err
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-out:
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
	expect("before")
	logger.Info("after")
	expect("after")
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
