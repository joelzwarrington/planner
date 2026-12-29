package planner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Settings are the user's choices. Those of the current directory come before those
// for all directories.
type Settings struct {
	Theme string `json:"theme,omitempty"` // its name, or empty if none was chosen
}

// settingsFile returns the file for the current directory if here is set, or the one
// for all directories.
func settingsFile(here bool) (string, error) {
	if here {
		return filepath.Join(stateDir, "settings.json"), nil
	}
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "planner", "settings.json"), err
}

func loadSettings(here bool) (Settings, error) {
	var s Settings
	name, err := settingsFile(here)
	if err != nil {
		return s, err
	}
	if err := loadJSON(name, &s); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Settings{}, err
	}
	return s, nil
}

// ThemeName returns the name of the theme that the user chose, or nothing if they
// didn't. It reports whether that's only for the current directory.
func ThemeName() (name string, here bool, err error) {
	s, err := loadSettings(true)
	if err != nil || s.Theme != "" {
		return s.Theme, true, err
	}
	s, err = loadSettings(false)
	return s.Theme, false, err
}

// SaveThemeName saves the name of a theme for all directories, or only for the
// current one if here is set. An empty name removes the choice.
func SaveThemeName(name string, here bool) error {
	s, err := loadSettings(here)
	if err != nil || s.Theme == name {
		return err
	}
	s.Theme = name
	file, err := settingsFile(here)
	if err != nil {
		return err
	}
	if here {
		if err := createStateDir(); err != nil {
			return err
		}
	}
	return saveJSON(file, s)
}
