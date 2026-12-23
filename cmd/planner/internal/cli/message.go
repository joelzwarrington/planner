package cli

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"sync"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/theme"
)

// Success tells that something was done.
func Success(cmd *cobra.Command, format string, args ...any) {
	show(cmd.ErrOrStderr(), "✓", func(t theme.Tokens) color.Color { return t.Success }, fmt.Sprintf(format, args...))
}

// Info tells something that isn't a change, such as why there was nothing to do.
func Info(cmd *cobra.Command, format string, args ...any) {
	show(cmd.ErrOrStderr(), "𝑖", func(t theme.Tokens) color.Color { return t.Muted }, fmt.Sprintf(format, args...))
}

// Warn tells something that the user may need to act on.
func Warn(cmd *cobra.Command, format string, args ...any) {
	show(cmd.ErrOrStderr(), "!", func(t theme.Tokens) color.Color { return t.Warning }, fmt.Sprintf(format, args...))
}

// Error tells why a command failed.
func Error(w io.Writer, err error) {
	show(w, "✗", func(t theme.Tokens) color.Color { return t.Destructive }, err.Error())
}

// Count returns a number of things, such as "2 events".
func Count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func show(w io.Writer, symbol string, pick func(theme.Tokens) color.Color, message string) {
	style := lipgloss.NewStyle().Bold(true)
	if t, ok := tokens(w); ok {
		style = style.Foreground(pick(t))
	}
	// This leaves out styles that w doesn't support, such as if it's a file.
	lipgloss.Fprintln(w, style.Render(symbol)+" "+clean(message))
}

// clean replaces control characters, such as those of an escape sequence, as items
// may come from someone else. Lines after the first are indented to line up.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	return strings.ReplaceAll(s, "\n", "\n  ")
}

// tokens returns the colors for w. There are none if it doesn't have colors, or if
// its background is unknown, as they might be unreadable.
func tokens(w io.Writer) (theme.Tokens, bool) {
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
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(out.Fd()) || !inForeground(os.Stdin) ||
		colorprofile.Detect(out, os.Environ()) < colorprofile.ANSI {
		return theme.Tokens{}, false
	}
	background, err := lipgloss.BackgroundColor(os.Stdin, out)
	if err != nil || background == nil {
		return theme.Tokens{}, false
	}
	isDark := color.GrayModel.Convert(background).(color.Gray).Y < 128
	return theme.Default().Tokens(isDark), true
}
