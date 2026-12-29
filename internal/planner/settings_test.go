package planner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemeName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", t.TempDir())
	t.Chdir(t.TempDir())
	expect := func(want string, wantHere bool) {
		t.Helper()
		if got, here, err := ThemeName(); got != want || here != wantHere || err != nil {
			t.Errorf("got %q, here %v, error %v, want %q, here %v", got, here, err, want, wantHere)
		}
	}
	save := func(name string, here bool) {
		t.Helper()
		if err := SaveThemeName(name, here); err != nil {
			t.Fatal(err)
		}
	}
	expect("", false)
	save("", true)
	if _, err := os.Stat(stateDir); err == nil {
		t.Error("removing nothing created a directory")
	}

	save("vivid", false)
	expect("vivid", false)
	save("mono", true)
	expect("mono", true)

	project := t.TempDir()
	t.Chdir(project)
	expect("vivid", false) // it's for all directories
	save("mono", true)
	save("", true)
	expect("vivid", false)

	if err := os.WriteFile(filepath.Join(project, stateDir, "settings.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ThemeName(); err == nil {
		t.Error("got no error for an invalid file")
	}
}
