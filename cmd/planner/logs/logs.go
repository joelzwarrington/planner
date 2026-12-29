// Package logs implements the "planner logs" command.
package logs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/log/v2"
	"github.com/nxadm/tail"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/planner"
)

// NewCommand returns the "logs" command.
func NewCommand() *cobra.Command {
	var follow bool
	var lines int
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Show what planner did in this directory",
		Long: `Show what planner did in this directory, both with commands and in the terminal UI.

This shows logs of all levels, unless --log-level is set.`,
		Example: `  planner logs --follow
  planner logs --log-level error`,
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if lines < 0 {
				return errors.New("--lines: can't be negative")
			}
			level := log.DebugLevel
			if cmd.Flags().Changed("log-level") {
				level = log.FromContext(cmd.Context()).GetLevel()
			}
			logger := log.NewWithOptions(cmd.OutOrStdout(), log.Options{
				Level:           level,
				ReportTimestamp: true,
			})

			records, end, err := lastRecords(cmd.Context(), logger, lines)
			if errors.Is(err, fs.ErrNotExist) {
				cli.Info(cmd, "There are no logs in this directory")
				return nil
			}
			if err != nil {
				return err
			}
			for _, r := range records {
				if err := logger.Handle(cmd.Context(), r); err != nil {
					return err
				}
			}
			if !follow {
				return nil
			}
			return followRecords(cmd.Context(), logger, end)
		},
	}
	flags := cmd.Flags()
	flags.BoolVarP(&follow, "follow", "f", false, "keep showing new logs")
	flags.IntVarP(&lines, "lines", "n", 1000, "number of logs to show, from the end")
	return cmd
}

// lastRecords returns the last n records that the handler is enabled for, and where
// in the file they end.
func lastRecords(ctx context.Context, h slog.Handler, n int) (records []slog.Record, end int64, err error) {
	f, err := os.Open(planner.LogFile)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	for r := bufio.NewReader(f); ; {
		line, err := r.ReadString('\n')
		if err == io.EOF { // a line without an end is still being written
			return records[max(0, len(records)-n):], end, nil
		}
		if err != nil {
			return nil, 0, err
		}
		end += int64(len(line))
		if record, ok := parse(line); ok && h.Enabled(ctx, record.Level) {
			records = append(records, record)
		}
	}
}

// followRecords handles the records that are added after the offset, until the
// context is done.
func followRecords(ctx context.Context, h slog.Handler, offset int64) error {
	t, err := tail.TailFile(planner.LogFile, tail.Config{
		Location:      &tail.SeekInfo{Offset: offset, Whence: io.SeekStart},
		Follow:        true,
		ReOpen:        true, // as it's replaced once it's too large
		CompleteLines: true,
		Logger:        tail.DiscardingLogger,
	})
	if err != nil {
		return err
	}
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-t.Lines:
			if !ok {
				return t.Err()
			}
			if line.Err != nil {
				return line.Err
			}
			if record, ok := parse(line.Text); ok && h.Enabled(ctx, record.Level) {
				if err := h.Handle(ctx, record); err != nil {
					return err
				}
			}
		}
	}
}

// parse returns the record that was logged as a line of JSON.
func parse(line string) (slog.Record, bool) {
	var builtin struct {
		Time  time.Time  `json:"time"`
		Level slog.Level `json:"level"`
		Msg   string     `json:"msg"`
	}
	var attrs map[string]any
	if json.Unmarshal([]byte(line), &builtin) != nil || json.Unmarshal([]byte(line), &attrs) != nil {
		return slog.Record{}, false
	}
	// The formatter escapes attributes but not the message, which may have the text
	// of an item from someone else.
	message := strings.ReplaceAll(command.Clean(builtin.Msg), "\n", "\n  ")
	record := slog.NewRecord(builtin.Time, builtin.Level, message, 0)
	for _, key := range slices.Sorted(maps.Keys(attrs)) {
		switch key {
		case slog.TimeKey, slog.LevelKey, slog.MessageKey:
		default:
			record.AddAttrs(slog.String(key, fmt.Sprint(attrs[key])))
		}
	}
	return record, true
}
