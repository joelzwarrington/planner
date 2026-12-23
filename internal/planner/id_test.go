package planner

import (
	"regexp"
	"testing"
)

var shortID = regexp.MustCompile(`^[0-9A-Za-z]{1,12}$`)

func TestNewIDFromText(t *testing.T) {
	free := func(string) bool { return false }
	id := newID("Buy milk", free)
	// Other versions of planner must make the same ID.
	if want := "Jiqvb2PbXnB9"; id != want {
		t.Errorf("got %q, want %q", id, want)
	}
	if other := newID("Buy bread", free); other == id {
		t.Errorf("got %q for different texts", id)
	}
	other := newID("Buy milk", func(taken string) bool { return taken == id })
	if other == id || !shortID.MatchString(other) {
		t.Errorf("got %q when %q is taken", other, id)
	}
}

func TestNewID(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		id := NewID()
		if !shortID.MatchString(id) || seen[id] {
			t.Fatalf("got %q, want a short ID that's new", id)
		}
		seen[id] = true
	}
}
