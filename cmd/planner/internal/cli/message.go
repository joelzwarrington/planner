package cli

import (
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/internal/theme"
)

// Success tells that something was done. Like the others below, it also logs it.
func Success(cmd *cobra.Command, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	slog.InfoContext(cmd.Context(), message)
	showSuccess(cmd.ErrOrStderr(), message)
}

// Info tells something that isn't a change, such as why there was nothing to do.
func Info(cmd *cobra.Command, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	slog.InfoContext(cmd.Context(), message)
	showInfo(cmd.ErrOrStderr(), message)
}

// Changed is an item that something was done to.
type Changed struct {
	Logged string   // what to log about it
	Row    []string // for [WriteRows], with the styles for stderr
}

// SuccessItems is like [Success], with the items below it as they are in lists. It logs
// those instead of the message.
func SuccessItems(cmd *cobra.Command, items []Changed, format string, args ...any) {
	showItems(cmd, showSuccess, items, fmt.Sprintf(format, args...))
}

// InfoItems is to [Info] what [SuccessItems] is to [Success].
func InfoItems(cmd *cobra.Command, items []Changed, format string, args ...any) {
	showItems(cmd, showInfo, items, fmt.Sprintf(format, args...))
}

func showItems(cmd *cobra.Command, show func(io.Writer, string), items []Changed, message string) {
	if len(items) == 0 {
		return
	}
	rows := make([][]string, len(items))
	for i, item := range items {
		slog.InfoContext(cmd.Context(), item.Logged)
		rows[i] = item.Row
	}
	show(cmd.ErrOrStderr(), message)
	WriteRows(cmd.ErrOrStderr(), rows) // fails if stderr is closed, like for other messages
}

// Warn tells something that the user may need to act on.
func Warn(cmd *cobra.Command, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	slog.WarnContext(cmd.Context(), message)
	show(cmd.ErrOrStderr(), "!", func(t theme.Tokens) color.Color { return t.Warning }, message)
}

// Count returns a number of things, such as "2 events".
func Count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func showSuccess(w io.Writer, message string) {
	show(w, "✓", func(t theme.Tokens) color.Color { return t.Success }, message)
}

func showInfo(w io.Writer, message string) {
	show(w, "𝑖", func(t theme.Tokens) color.Color { return t.Muted }, message)
}

func show(w io.Writer, symbol string, pick func(theme.Tokens) color.Color, message string) {
	style := lipgloss.NewStyle().Bold(true)
	if t, ok := Tokens(w); ok {
		style = style.Foreground(pick(t))
	}
	// This leaves out styles that w doesn't support, such as if it's a file.
	lipgloss.Fprintln(w, style.Render(symbol)+" "+clean(message))
}

// clean replaces control characters, and indents lines after the first to line up.
func clean(s string) string {
	return strings.ReplaceAll(command.Clean(s), "\n", "\n  ")
}

// Tokens returns the colors for w. There are none if it doesn't have colors, or if
// its background is unknown, as they might be unreadable.
func Tokens(w io.Writer) (theme.Tokens, bool) {
	switch w {
	case os.Stdout:
		return stdoutTokens()
	case os.Stderr:
		return stderrTokens()
	}
	return theme.Tokens{}, false
}

// These ask the terminal only once, as they have to wait for the answer.
var (
	stdoutTokens = sync.OnceValues(func() (theme.Tokens, bool) { return askTokens(os.Stdout) })
	stderrTokens = sync.OnceValues(func() (theme.Tokens, bool) { return askTokens(os.Stderr) })
)

func askTokens(out *os.File) (theme.Tokens, bool) {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(out.Fd()) || !command.InForeground(os.Stdin) ||
		colorprofile.Detect(out, os.Environ()) < colorprofile.ANSI {
		return theme.Tokens{}, false
	}
	background, err := lipgloss.BackgroundColor(os.Stdin, out)
	if err != nil || background == nil {
		return theme.Tokens{}, false
	}
	isDark := color.GrayModel.Convert(background).(color.Gray).Y < 128
	t, _ := theme.Load() // main tells about the error
	return t.Tokens(isDark), true
}
