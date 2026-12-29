package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"charm.land/log/v2"
)

func run(t *testing.T, args ...string) (*log.Logger, error) {
	t.Helper()
	logger := log.New(io.Discard)
	cmd := newCommand()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(log.WithContext(t.Context(), logger))
	return logger, err
}

func TestLogLevel(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want log.Level
	}{
		{"default", []string{"init"}, log.InfoLevel},
		{"debug", []string{"init", "--log-level", "debug"}, log.DebugLevel},
		{"warn", []string{"init", "--log-level", "warn"}, log.WarnLevel},
		{"error before the command", []string{"--log-level", "error", "init"}, log.ErrorLevel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			logger, err := run(t, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if got := logger.GetLevel(); got != tt.want {
				t.Errorf("got level %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInvalidLogLevel(t *testing.T) {
	for _, level := range []string{"loud", "fatal", ""} {
		t.Chdir(t.TempDir())
		_, err := run(t, "init", "--log-level", level)
		if err == nil || !strings.Contains(err.Error(), "--log-level") {
			t.Errorf("level %q: got error %v, want one about --log-level", level, err)
		}
	}
}

func TestEditNeedsMoreThanLogLevel(t *testing.T) {
	for _, items := range []string{"tasks", "events"} {
		t.Chdir(t.TempDir())
		if _, err := run(t, "init"); err != nil {
			t.Fatal(err)
		}
		_, err := run(t, items, "edit", "1", "--log-level", "debug")
		if err == nil || !strings.Contains(err.Error(), "nothing to change") {
			t.Errorf("%s: got error %v, want nothing to change", items, err)
		}
	}
}

func TestVersion(t *testing.T) {
	output := func(arg string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := newCommand()
		cmd.SetArgs([]string{arg})
		cmd.SetOut(&out)
		if err := cmd.ExecuteContext(log.WithContext(t.Context(), log.New(io.Discard))); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	got, want := output("version"), output("--version")
	if got != want || !strings.HasPrefix(got, "planner version ") {
		t.Errorf("got %q, want the same as --version, %q", got, want)
	}
}
