package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestViewGoldens locks in palette.View() output for representative
// states. Goldens store plaintext (ANSI escapes stripped) so diffs
// stay readable and style tweaks don't break layout assertions.
//
// Regenerate with: go test ./palette/... -run TestViewGoldens -update
func TestViewGoldens(t *testing.T) {
	const width, height = 60, 20

	demoCommands := []paletteItem{
		paletteCommand{Name: "Open file", Desc: "open a file in the editor"},
		paletteCommand{Name: "Save", Desc: "save the current buffer"},
		paletteCommand{Name: "Open in new tab", Desc: "open in a new tab"},
		paletteCommand{Name: "Quit", Desc: "exit the program"},
	}

	demoResults := []paletteItem{
		testItem{name: "result one"},
		testItem{name: "result two"},
		testItem{name: "result three"},
	}

	manyItems := make([]paletteItem, 10)
	for i := range manyItems {
		manyItems[i] = paletteCommand{Name: string(rune('a' + i))}
	}

	cases := []struct {
		name  string
		setup func() paletteModel
	}{
		{
			name: "empty",
			setup: func() paletteModel {
				m := newPalette()
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "command_all",
			setup: func() paletteModel {
				m := newPalette(withSeeded(demoCommands), withPalettePageSize(4))
				m.input.SetValue(">")
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "command_filtered",
			setup: func() paletteModel {
				m := newPalette(withSeeded(demoCommands), withPalettePageSize(4))
				m.input.SetValue(">open")
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "search_loading",
			setup: func() paletteModel {
				m := newPalette(withPaletteModes(searchMode()), withPalettePageSize(3))
				m.input.SetValue("foo")
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				m.loading = true
				return m
			},
		},
		{
			name: "search_with_results",
			setup: func() paletteModel {
				m := newPalette(withPaletteModes(searchMode()), withPalettePageSize(3))
				m.input.SetValue("foo")
				m.results["search"] = demoResults
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "search_empty_results",
			setup: func() paletteModel {
				m := newPalette(withPaletteModes(searchMode()), withPalettePageSize(3))
				m.input.SetValue("foo")
				m.results["search"] = []paletteItem{} // explicitly empty
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "search_empty_with_message",
			setup: func() paletteModel {
				m := newPalette(withPaletteModes(searchMode()), withPalettePageSize(3), withPaletteEmptyMessage("No matches"))
				m.input.SetValue("foo")
				m.results["search"] = []paletteItem{}
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
		{
			name: "pagination_page_two_of_three",
			setup: func() paletteModel {
				m := newPalette(withSeeded(manyItems), withPalettePageSize(4))
				m.input.SetValue(">")
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				m.cursor = 4 // first item of page 2 (pages: [0-3],[4-7],[8-9])
				return m
			},
		},
		{
			name: "help_disabled",
			setup: func() paletteModel {
				m := newPalette(withSeeded(demoCommands), withPalettePageSize(4), withPaletteHelp(false))
				m.input.SetValue(">")
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				return m
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.setup()
			got := ansi.Strip(m.View())

			path := filepath.Join("testdata", "view_"+tc.name+".golden")
			if *updateGolden {
				if err := os.MkdirAll("testdata", 0o755); err != nil {
					t.Fatalf("mkdir testdata: %v", err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatalf("write golden: %v", err)
				}
				return
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with -update to create): %v", err)
			}
			if !bytes.Equal([]byte(got), want) {
				t.Errorf("View mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", tc.name, got, want)
			}
		})
	}
}
