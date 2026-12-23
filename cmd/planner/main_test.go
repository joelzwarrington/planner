package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"charm.land/log/v2"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var logs bytes.Buffer
	cmd := newCommand()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(log.WithContext(t.Context(), log.New(&logs)))
	return logs.String(), err
}

func TestLogLevel(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		logged bool
	}{
		{"default", []string{"init"}, true},
		{"debug", []string{"init", "--log-level", "debug"}, true},
		{"info", []string{"init", "--log-level", "info"}, true},
		{"warn", []string{"init", "--log-level", "warn"}, false},
		{"error before the command", []string{"--log-level", "error", "init"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			logs, err := run(t, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(logs, "created"); got != tt.logged {
				t.Errorf("logs = %q, want info logged: %t", logs, tt.logged)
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
