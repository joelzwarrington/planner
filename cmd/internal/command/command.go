// Package command runs the commands of planner and plannerd.
package command

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/theme"
)

// Execute runs a command with help in the colors of a theme, and shows its error, if
// any.
func Execute(ctx context.Context, cmd *cobra.Command, t theme.Theme) error {
	cmd.CompletionOptions.HiddenDefaultCmd = true
	// Fang asks the terminal for its background, even if it's only for an error.
	if term.IsTerminal(os.Stdout.Fd()) && !InForeground(os.Stdout) {
		err := cmd.ExecuteContext(ctx)
		if err != nil {
			showPlain(cmd, err)
		}
		return err
	}
	return fang.Execute(ctx, cmd,
		fang.WithColorSchemeFunc(colorScheme(t)),
		fang.WithErrorHandler(func(w io.Writer, styles fang.Styles, err error) {
			if f, ok := cmd.ErrOrStderr().(term.File); !ok || !term.IsTerminal(f.Fd()) {
				showPlain(cmd, err)
				return
			}
			// Fang would capitalize the first word, which may be a flag or file.
			styles.ErrorText = styles.ErrorText.UnsetTransform()
			fang.DefaultErrorHandler(w, styles, errors.New(Sentence(err)))
		}),
		fang.WithoutManpage(),
		fang.WithoutVersion(), // as commands have their own
	)
}

// showPlain shows an error on a line that says where it's from, such as for logs.
func showPlain(cmd *cobra.Command, err error) {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s\n", cmd.Name(), message(err))
}

// Sentence returns the text of an error to show on its own.
func Sentence(err error) string { return sentence(message(err)) }

// message returns the text of an error.
func message(err error) string {
	// Go's own would read like it's telling the user to open a file.
	if pathErr, ok := err.(*fs.PathError); ok {
		return Clean(fmt.Sprintf("can't %s %s: %v", pathErr.Op, pathErr.Path, pathErr.Err))
	}
	return Clean(err.Error())
}

// sentence capitalizes the first word of s, unless it's something that the user may
// have to type as it is, such as a flag or file.
func sentence(s string) string {
	word, _, _ := strings.Cut(s, " ")
	if word == "" || strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsLower(r) && r != '\'' }) {
		return s
	}
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:]
}

// Clean replaces control characters, such as those of an escape sequence, as items
// may come from someone else.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
}

// colorScheme returns a theme's colors for help.
func colorScheme(th theme.Theme) fang.ColorSchemeFunc {
	return func(lightDark lipgloss.LightDarkFunc) fang.ColorScheme {
		pick := func(token func(theme.Tokens) color.Color) color.Color {
			return lightDark(token(th.Light), token(th.Dark))
		}
		text := pick(func(t theme.Tokens) color.Color { return t.Text })
		muted := pick(func(t theme.Tokens) color.Color { return t.Muted })
		primary := pick(func(t theme.Tokens) color.Color { return t.Primary })
		return fang.ColorScheme{
			Base:           text,
			Title:          primary,
			Description:    text,
			Codeblock:      pick(func(t theme.Tokens) color.Color { return t.Surface }),
			Program:        primary,
			Command:        primary,
			Argument:       text,
			DimmedArgument: muted,
			QuotedString:   pick(func(t theme.Tokens) color.Color { return t.Info }),
			Flag:           pick(func(t theme.Tokens) color.Color { return t.Tertiary }),
			FlagDefault:    muted,
			Comment:        muted,
			ErrorHeader: [2]color.Color{
				pick(func(t theme.Tokens) color.Color { return t.OnDestructive }),
				pick(func(t theme.Tokens) color.Color { return t.Destructive }),
			},
		}
	}
}
